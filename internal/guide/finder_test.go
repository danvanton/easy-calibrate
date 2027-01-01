package guide

import (
	"fmt"
	"math"
	"math/rand"
	"strings"
	"testing"

	"github.com/danvanton/easy-calibrate/internal/follow"
	"github.com/danvanton/easy-calibrate/internal/meter"
	"github.com/danvanton/easy-calibrate/internal/patterns"
	"github.com/danvanton/easy-calibrate/internal/session"
)

// playInto reads every pattern of a step's video.
func playInto(t *testing.T, s *session.Session, tv *meter.SimTV, st Step) {
	t.Helper()
	v, ok := VideoFor(s, st)
	if !ok {
		t.Fatalf("no video in %+v", st)
	}
	var res follow.Result
	for _, sl := range v.Slots[:v.Patterns()] {
		tv.ShowColor(sl.Patch.Signal, sl.Patch.Color, sl.Patch.Rel)
		res.Got = append(res.Got, follow.Got{Patch: sl.Patch, XYZ: tv.XYZ()})
	}
	if err := AddVideo(s, st, res); err != nil {
		t.Fatal(err)
	}
}

// find runs the test on a TV and returns the session at the first fine step.
func find(t *testing.T, f patterns.Format, points int, tv *meter.SimTV) *session.Session {
	t.Helper()
	s := session.New(session.Setup{Format: f, Step: 5, Videos: true}, "")
	s.Phase = PhaseFineAsk
	if err := ChooseFine(s, points); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 20; i++ {
		st := Next(s)
		switch {
		case strings.HasPrefix(st.Phase, finePrefix):
			return s
		case st.Phase == PhaseFindAsk:
			if err := ChooseFinder(s, true); err != nil {
				t.Fatal(err)
			}
		case st.Kind == "video":
			playInto(t, s, tv, st)
		case st.Kind == "adjust":
			if Redoable(s) != nil {
				t.Error("a reading can be redone in the middle of the test")
			}
			apply(t, s, tv, st)
		default:
			t.Fatalf("unexpected step %+v", st)
		}
	}
	t.Fatal("never got to fine-tuning")
	return nil
}

func TestFindControls(t *testing.T) {
	for _, f := range []patterns.Format{patterns.SDR, patterns.HDR10} {
		for _, points := range []int{10, 20} {
			for _, scale := range []float64{1, 0.9, 0.8, 0.75, 0.65, 1.12} {
				t.Run(fmt.Sprint(f, " ", points, " ", scale), func(t *testing.T) {
					wrong := 0.0
					for seed := int64(0); seed < 20; seed++ {
						rng := rand.New(rand.NewSource(seed))
						tv := meter.NewSimTV(f == patterns.HDR10)
						tv.PointScale = scale
						tv.Noise = 0.002 + 0.003*rng.Float64()
						tv.Peak *= 0.6 + 0.8*rng.Float64()
						for i := range tv.GainErr {
							tv.GainErr[i] = 16 * (rng.Float64() - 0.5)
						}
						s := find(t, f, points, tv)
						if !s.Finder.Done || s.Finder.Result == "" {
							t.Fatalf("finder %+v", s.Finder)
						}
						for c, v := range s.Controls {
							if v != 0 {
								t.Errorf("%s left at %v", c, v)
							}
						}
						if s.Finder.Map == nil && !strings.HasPrefix(s.Finder.Result, "The controls change the grays") {
							t.Errorf("seed %d: %s", seed, s.Finder.Result)
						}
						// Each gray from 20 % up gets the control that is really nearest.
						for _, l := range fineLevels(s) {
							c, _ := fineControl(s, l)
							if l >= 20 {
								wrong = math.Max(wrong, math.Abs(c*scale-l))
							}
						}
					}
					t.Logf("controls are at most %.1f%% away from their gray", wrong)
					// Past the lightest control that was tested, it can be one step off.
					if limit := 0.6*100/float64(points) + 3.5; wrong > limit {
						t.Errorf("a control is %.1f%% away from its gray", wrong)
					}
				})
			}
		}
	}
}

// Without an effect, or with one that makes no sense, it goes by the names.
func TestFindNothing(t *testing.T) {
	still := meter.NewSimTV(true)
	s := session.New(session.Setup{Format: patterns.HDR10, Videos: true}, "")
	s.Phase = PhaseFineAsk
	if err := ChooseFine(s, 10); err != nil {
		t.Fatal(err)
	}
	if err := ChooseFinder(s, true); err != nil {
		t.Fatal(err)
	}
	playInto(t, s, still, Next(s))
	for _, c := range Next(s).Changes { // logged, but the TV doesn't follow
		if _, err := s.AddAdjustment(c.Control, c.To, true); err != nil {
			t.Fatal(err)
		}
	}
	playInto(t, s, still, Next(s))
	st := Next(s)
	if s.Finder.Map != nil || !strings.Contains(st.Message, "couldn't tell") || len(st.Changes) != 4 || st.Changes[0].To != 0 {
		t.Errorf("%+v", st)
	}
	if c, ok := fineControl(s, 60); c != 60 || !ok {
		t.Errorf("60%% gray uses %v", c)
	}
}

// A control that does nothing isn't mistaken for the other one of its color.
func TestFindDeadControl(t *testing.T) {
	grays := func(moved map[float64]int) (out []session.FinderGray) {
		tv := meter.NewSimTV(true)
		tv.Noise = 0
		for c, ch := range moved {
			tv.Adjust(fmt.Sprintf("%s %v%%", [3]string{"Red", "Green", "Blue"}[ch], c), -10)
		}
		tv.PointScale = 0.8
		for _, l := range patterns.FinderLevels() {
			tv.Show(patterns.NewPatch(patterns.HDR10, 1, l).Signal)
			out = append(out, session.FinderGray{Level: l, XYZ: tv.XYZ()})
		}
		return out
	}
	moves := map[string]float64{"Red 20%": -10, "Blue 40%": -10, "Red 60%": -10, "Blue 80%": -10}
	s := session.New(session.Setup{Format: patterns.HDR10}, "")
	found, _ := findControls(grays(nil), grays(map[float64]int{40: 2, 60: 0, 80: 2}), moves, Gamut(s))
	if _, ok := found[20]; ok || math.Abs(found[60]-48) > 2 || math.Abs(found[40]-32) > 2 || math.Abs(found[80]-64) > 2 {
		t.Errorf("%v", found)
	}
}

func TestSkipFinder(t *testing.T) {
	for _, at := range []string{findBase, findNudge, findAfter, findBack} {
		tv := meter.NewSimTV(true)
		s := session.New(session.Setup{Format: patterns.HDR10, Videos: true}, "")
		s.Phase = PhaseFineAsk
		if err := ChooseFine(s, 10); err != nil {
			t.Fatal(err)
		}
		if err := ChooseFinder(s, true); err != nil {
			t.Fatal(err)
		}
		for st := Next(s); st.Phase != at; st = Next(s) {
			if st.Kind == "video" {
				playInto(t, s, tv, st)
			} else {
				apply(t, s, tv, st)
			}
		}
		if err := Skip(s, at, false); err != nil {
			t.Fatal(err)
		}
		st := Next(s)
		if at == findAfter { // the controls are still lowered
			if st.Phase != findBack || len(st.Changes) != 4 {
				t.Errorf("skipped %s: %+v", at, st)
			}
			apply(t, s, tv, st)
			st = Next(s)
		}
		if st.Phase != "fine:100" {
			t.Errorf("skipped %s: %+v", at, st)
		}
	}
}

// On a TV whose controls sit somewhere else, the test makes fine-tuning work.
func TestFineTuningAfterFinder(t *testing.T) {
	var worst [2]float64
	for i, videos := range []bool{false, true} {
		tv := meter.NewSimTV(true)
		tv.PointScale = 0.75
		s := session.New(session.Setup{Format: patterns.HDR10, Step: 5}, "")
		walkOn(t, s, tv, 0)
		s.Setup.Videos = videos
		if err := ChooseFine(s, 20); err != nil {
			t.Fatal(err)
		}
		// The sweep at the end is read from single files either way.
		for st := Next(s); st.Kind != "done" && st.Phase != PhaseSweep; st = Next(s) {
			s.Setup.Videos = videos
			switch st.Kind {
			case "video":
				playInto(t, s, tv, st)
			case "choose":
				if err := ChooseFinder(s, true); err != nil {
					t.Fatal(err)
				}
			case "adjust":
				apply(t, s, tv, st)
			case "read":
				tv.Show(st.Patch.Signal)
				c := tv.XYZ()
				s.AddReading(session.Reading{Phase: st.Phase, Cycle: st.Cycle, Level: st.Patch.Level, XYZ: c, Eval: Evaluate(s, *st.Patch, c)})
			}
		}
		s.Setup.Videos = false
		walkOn(t, s, tv, 0)
		for _, l := range []float64{30, 40, 50, 60, 70} {
			worst[i] = max(worst[i], finalDE(s, l))
		}
	}
	t.Logf("worst gray from 30%% to 70%%: %.2f by name, %.2f after the test", worst[0], worst[1])
	if worst[1] >= worst[0] || worst[1] > 1.5 {
		t.Errorf("worst gray: %.2f by name, %.2f after the test", worst[0], worst[1])
	}
}
