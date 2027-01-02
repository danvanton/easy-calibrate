package guide

import (
	"reflect"
	"strings"
	"testing"

	"github.com/danvanton/easy-calibrate/internal/colorsci"
	"github.com/danvanton/easy-calibrate/internal/meter"
	"github.com/danvanton/easy-calibrate/internal/patterns"
	"github.com/danvanton/easy-calibrate/internal/session"
)

func readWith(s *session.Session, st Step, c colorsci.XYZ) session.Reading {
	return s.AddReading(session.Reading{Phase: st.Phase, Cycle: st.Cycle, Level: st.Patch.Level, Color: st.Patch.Color, XYZ: c,
		Eval: Evaluate(s, *st.Patch, c), Warning: PatternWarning(s, *st.Patch, c)})
}

// In every phase, a reading of the wrong pattern can be redone and leaves
// nothing behind, also when the user already made the change it suggested.
func TestRedoInEveryPhase(t *testing.T) {
	tv := meter.NewSimTV(false)
	s := session.New(session.Setup{Format: patterns.SDR, BeforeSweep: true, Brightness: true, Color: true}, "")
	phases, followed := map[string]bool{}, map[string]bool{}
	asked := false
	for i := 0; ; i++ {
		if i > 600 {
			t.Fatalf("session did not finish; phase %s", s.Phase)
		}
		st := Next(s)
		switch st.Kind {
		case "choose":
			points := 0
			if !asked {
				points, asked = 10, true
			}
			if err := ChooseFine(s, points); err != nil {
				t.Fatal(err)
			}
		case "enter":
			if err := s.Correct(st.Controls[0], 50); err != nil {
				t.Fatal(err)
			}
		case "adjust":
			apply(t, s, tv, st)
		case "read":
			before := s.MarkUndo(0)
			bad := readWith(s, st, colorsci.XYZ{X: 3, Y: 2, Z: 9})
			adjusted := 0
			// Follow the wrong suggestion once per round; after every reading,
			// no session could converge.
			if after := Next(s); after.Kind == "adjust" && !followed[stopKey(s)] {
				followed[stopKey(s)] = true
				apply(t, s, tv, after)
				adjusted = len(after.Changes)
				Next(s)
			}
			if err := Redo(s, bad.ID); err != nil {
				t.Fatalf("%s: %v", st.Phase, err)
			}
			again := Next(s)
			if again.Kind != "read" || again.Phase != st.Phase || again.Cycle != st.Cycle || again.Patch.File != st.Patch.File || !strings.Contains(again.Message, st.Patch.File) {
				t.Fatalf("after redo in %s: %+v", st.Phase, again)
			}
			got := s.MarkUndo(0)
			got.Adjustments -= adjusted // the changes are still set on the TV
			if !reflect.DeepEqual(got, before) {
				t.Fatalf("%s: redo left something behind\n got %+v\nwant %+v", st.Phase, got, before)
			}
			for _, a := range s.Adjustments {
				if a.ReadingBefore == bad.ID || a.ReadingAfter == bad.ID {
					t.Fatalf("%s: change still tied to the discarded reading: %+v", st.Phase, a)
				}
			}
			tv.ShowColor(st.Patch.Signal, st.Patch.Color, st.Patch.Rel)
			if r := readWith(s, again, tv.XYZ()); r.ID == bad.ID {
				t.Fatal("reused the ID of a discarded reading")
			}
			phases[strings.SplitN(st.Phase, ":", 2)[0]] = true
		case "done":
			for _, p := range []string{"before", "brightness", "peak", "noise", "gain", "offset", "fine", "color", "sweep"} {
				if !phases[p] {
					t.Errorf("never redid a reading in %s", p)
				}
			}
			for _, l := range []float64{20, 80, 100} {
				if de := finalDE(s, l); de >= s.Setup.PassDE {
					t.Errorf("%v%% gray ended at %.1f", l, de)
				}
			}
			// From the report, one step of the final sweep can be redone alone.
			ids := Redoable(s)
			if len(ids) != len(s.FullPlan()) {
				t.Fatalf("%d of %d sweep readings can be redone", len(ids), len(s.FullPlan()))
			}
			want := *s.Reading(ids[5])
			n := len(s.Readings)
			if err := Redo(s, want.ID); err != nil {
				t.Fatal(err)
			}
			st := Next(s)
			if st.Kind != "read" || st.Patch.Level != want.Level || st.Patch.Color != want.Color || s.End != nil {
				t.Fatalf("redo from the report: %+v", st)
			}
			readWith(s, st, want.XYZ)
			if st := Next(s); st.Kind != "done" || len(s.Readings) != n {
				t.Fatalf("after redoing one step: %+v, %d readings", st, len(s.Readings))
			}
			return
		}
	}
}

// Redoing again and again goes further back, across phases.
func TestRedoFurtherBack(t *testing.T) {
	tv := meter.NewSimTV(false)
	s := session.New(session.Setup{Format: patterns.SDR}, "")
	for len(s.PhaseReadings(PhaseGain, 1)) == 0 {
		st := Next(s)
		tv.Show(st.Patch.Signal)
		readWith(s, st, tv.XYZ())
	}
	for len(s.Readings) > 0 {
		Next(s)
		if err := Redo(s, Redoable(s)[0]); err != nil {
			t.Fatal(err)
		}
	}
	if st := Next(s); st.Phase != PhaseWhite || s.Noise != 0 {
		t.Fatalf("not back at the start: %+v", st)
	}
	if Redoable(s) != nil || Redo(s, 1) == nil {
		t.Fatal("nothing left to redo")
	}
}

// Sessions started with v0.1.0 have no undo points; sweeps can still be redone.
func TestRedoOldSession(t *testing.T) {
	s := session.New(session.Setup{Format: patterns.HDR10, BeforeSweep: true}, "")
	for i := 0; i < 3; i++ {
		readWith(s, Next(s), colorsci.D65(float64(i)))
	}
	s.Undo = nil
	if err := Redo(s, 2); err != nil {
		t.Fatal(err)
	}
	if st := Next(s); st.Patch.Level != 0 {
		t.Fatalf("got %+v, want black again", st)
	}
	s.AddReading(session.Reading{Phase: PhaseGain, Cycle: 1, Level: 80})
	s.Undo = nil
	if ids := Redoable(s); ids != nil {
		t.Fatalf("no state to go back to, but %v can be redone", ids)
	}
}

func TestPatternWarning(t *testing.T) {
	type c struct {
		name      string
		format    patterns.Format
		level     float64
		color     string
		prevNits  float64
		nextLevel float64
		nextColor string
		next      colorsci.XYZ
		warn      bool
	}
	white, _ := session.New(session.Setup{Format: patterns.HDR10, Color: true}, "").ColorPatch("White")
	red, _ := session.New(session.Setup{Format: patterns.HDR10, Color: true}, "").ColorPatch("Red")
	for _, tc := range []c{
		{"10% read while black plays", patterns.HDR10, 0, "", 0.02, 10, "", colorsci.D65(0.02), true},
		{"a normal 10%", patterns.HDR10, 0, "", 0.02, 10, "", colorsci.D65(0.3), false},
		{"5% crushed to black", patterns.HDR10, 0, "", 0.02, 5, "", colorsci.D65(0.02), false},
		{"40% while 30% plays", patterns.SDR, 30, "", 7, 40, "", colorsci.D65(7.1), true},
		{"90% and 100% above the TV's peak", patterns.HDR10, 90, "", 700, 100, "", colorsci.D65(702), false},
		{"red while white plays", patterns.HDR10, white.Level, "White", 92, red.Level, "Red", colorsci.D65(92), true},
		{"red", patterns.HDR10, white.Level, "White", 92, red.Level, "Red", red.Rel.Scale(92), false},
		{"the same pattern again", patterns.SDR, 80, "", 70, 80, "", colorsci.D65(70), false},
	} {
		step := 10.0
		if tc.nextLevel == 5 {
			step = 5
		}
		s := session.New(session.Setup{Format: tc.format, Step: step, Color: true}, "")
		s.AddReading(session.Reading{Phase: PhaseBefore, Level: tc.level, Color: tc.color, XYZ: colorsci.D65(tc.prevNits)})
		p := s.Patch(tc.nextLevel)
		if tc.nextColor != "" {
			p, _ = s.ColorPatch(tc.nextColor)
		}
		if got := PatternWarning(s, p, tc.next); (got != "") != tc.warn {
			t.Errorf("%s: warning %q", tc.name, got)
		}
	}
}

// A session where every pattern is right never warns.
func TestNoFalsePatternWarnings(t *testing.T) {
	for _, f := range []patterns.Format{patterns.SDR, patterns.HDR10} {
		for _, step := range []float64{5, 10} {
			tv := meter.NewSimTV(f == patterns.HDR10)
			s := session.New(session.Setup{Format: f, BeforeSweep: true, Color: true, Step: step}, "")
			walkOn(t, s, tv, 0)
			all := s.Readings
			for i, r := range all {
				p := s.Patch(r.Level)
				if r.Color != "" {
					p, _ = s.ColorPatch(r.Color)
				}
				s.Readings = all[:i:i]
				if w := PatternWarning(s, p, r.XYZ); w != "" {
					t.Errorf("%s: %s", f, w)
				}
			}
		}
	}
}

// Blue ended by going back to its best values without a reading, and the first
// cyan reading was still blue. The app compared it only with the last blue one.
func TestPatternWarningAfterGoingBack(t *testing.T) {
	s := session.New(session.Setup{Format: patterns.SDR, Color: true}, "")
	s.AddReading(session.Reading{Phase: PhaseWhite, Level: 100, XYZ: colorsci.XYZ{X: 360.6, Y: 395.6, Z: 433.1}})
	blue, _ := s.ColorPatch("Blue")
	cyan, _ := s.ColorPatch("Cyan")
	for _, x := range []colorsci.XYZ{{X: 41.27, Y: 16.01, Z: 206.3}, {X: 23.37, Y: 7.866, Z: 119.3}, {X: 45.99, Y: 19.09, Z: 228}} {
		s.AddReading(session.Reading{Phase: ColorPhase("Blue"), Cycle: 1, Level: blue.Level, Color: "Blue", XYZ: x})
	}
	if PatternWarning(s, cyan, colorsci.XYZ{X: 41.16, Y: 15.97, Z: 205.8}) == "" {
		t.Error("no warning for blue read as cyan")
	}
	if w := PatternWarning(s, cyan, colorsci.XYZ{X: 109.6, Y: 182.3, Z: 207.3}); w != "" {
		t.Error(w)
	}
}
