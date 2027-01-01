package hdr

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"
)

// Windows dims a laptop's own screen in HDR, before the profile.
func TestDimmedScreen(t *testing.T) {
	for _, dim := range []float64{0.4, 1 / 1.5635, 1 / 1.2, 1, 1.3} {
		for _, original := range []bool{true, false} {
			t.Run(fmt.Sprintf("%.2f, a profile before: %v", dim, original), func(t *testing.T) {
				s := NewSim()
				s.Dim, s.NeedsReload, s.Spreads = dim, true, true
				if p := s.loaded; p != nil { // far more than it can do
					p.Peak, p.Full = 2500, 2500
					b, err := p.Encode(time.Unix(0, 0))
					must(t, err)
					s.profiles[SimOriginal] = b
				}
				if !original {
					delete(s.profiles, SimOriginal)
					s.current = ""
					s.load()
				}
				r := runner(t, s, t.TempDir())
				measured(t, r, s)
				must(t, r.Apply(all))
				st := wait(t, r)
				if st.Phase != Done || st.Error != "" || st.AfterScore.GrayAvg > 1 || st.AfterScore.LightAvg > 3 || st.AfterScore.ColorAvg > 1.5 {
					t.Fatalf("%s %q %+v", st.Phase, st.Error, st.AfterScore)
				}
				if d, _ := s.Displays(); math.Abs(d[0].Peak/st.Told[0]-1) > 0.01 || math.Abs(st.NewPeak/st.AfterScore.Peak-1) > 0.03 || !strings.Contains(st.Profile, fmt.Sprintf(" %.0f nits ", st.NewPeak)) {
					t.Errorf("Windows tells games %.0f nits, measured %.0f, called %s", d[0].Peak, st.AfterScore.Peak, st.Profile)
				}
				must(t, r.UndoNow(simKey))
				if original {
					onlyOriginal(t, s)
				} else if s.current != "" || len(s.profiles) != 0 {
					t.Errorf("left behind: %s, %d profiles", s.current, len(s.profiles))
				}
			})
		}
	}
}

func TestDimmedScreenTrouble(t *testing.T) {
	s := NewSim()
	s.Dim = 0.64
	r := runner(t, s, t.TempDir())
	n := 0
	s.OnShow = func(Patch) {
		if n++; n == 10 {
			s.Dim = 0.5
		}
	}
	must(t, r.Begin(simKey, Gamma22, SimMeter{Sim: s}))
	must(t, r.Measure())
	if st := wait(t, r); st.Phase != Placing || !strings.Contains(st.Error, "brightness changed") {
		t.Errorf("%s %q", st.Phase, st.Error)
	}
	onlyOriginal(t, s)

	s.OnShow = nil
	measured(t, r, s)
	s.Stubborn = true
	must(t, r.Apply(all))
	if st := wait(t, r); st.Phase != Review || !strings.Contains(st.Error, "didn't take") {
		t.Errorf("%s %q", st.Phase, st.Error)
	}

	// Another brightness between measuring and correcting is fine.
	s.Stubborn = false
	s.load()
	s.Dim = 0.8
	must(t, r.Apply(all))
	if st := wait(t, r); st.Phase != Done || st.AfterScore.LightAvg > 3 {
		t.Errorf("%s %q %+v", st.Phase, st.Error, st.AfterScore)
	}
}
