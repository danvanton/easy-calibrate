package guide

import (
	"strings"
	"testing"

	"github.com/danvanton/easy-calibrate/internal/meter"
	"github.com/danvanton/easy-calibrate/internal/patterns"
	"github.com/danvanton/easy-calibrate/internal/session"
)

// Every menu change in a full session on a known TV comes with directions for
// the control it asks for, and an unknown TV gets none but still finishes.
func TestDirections(t *testing.T) {
	setup := session.Setup{TV: "Hisense 55U8H", Format: patterns.HDR10, Step: 5, Color: true}
	s := session.New(setup, "")
	picks := map[string]string{}
	for _, st := range walkOn(t, s, meter.NewSimTV(true), 20) {
		if (st.Where != nil) != (st.Kind == "adjust" || st.Kind == "choose") {
			t.Fatalf("%s %s: directions %+v", st.Kind, st.Phase, st.Where)
		}
		if st.Kind == "adjust" {
			c := st.Suggestion.Control
			if st.Where.Pick[c] == "" {
				t.Errorf("no directions for %s", c)
			}
			if level, ok := phaseLevel(st.Phase); ok && (st.Where.Note != "") != (level >= 30 && level <= 45) {
				t.Errorf("%s: note %q", c, st.Where.Note)
			}
			picks[c] = strings.Join(append(st.Where.Path, st.Where.Likely...), ">") + "|" + st.Where.Pick[c]
		}
	}
	for part, want := range map[string]string{
		" Gain": "White Balance>2-point|", " Hue": "Color Tuner|Set Color to", "95%": "White Balance>20-point|Set the level to 95%",
	} {
		found := false
		for c, got := range picks {
			if strings.HasSuffix(c, part) {
				found = true
				if !strings.Contains(got, want) {
					t.Errorf("%s: %s", c, got)
				}
			}
		}
		if !found {
			t.Errorf("no change ending in %q", part)
		}
	}

	setup.TV = "Some other TV"
	_, steps := walk(t, setup, meter.NewSimTV(true))
	for _, st := range steps {
		if st.Where != nil {
			t.Fatalf("directions for an unknown TV: %+v", st.Where)
		}
	}
}

// Someone who can't find or use the 2-point menu can carry on without it.
func TestSkipWhiteBalance(t *testing.T) {
	for _, phase := range []string{PhaseGain, PhaseOffset, PhaseBest} {
		s := session.New(session.Setup{Color: true}, "")
		s.Phase = phase
		if Skip(s, "sweep", true) == nil {
			t.Error("skipped a sweep")
		}
		if err := Skip(s, phase, true); err != nil || s.Phase != PhaseFineAsk {
			t.Fatalf("%s: %s %v", phase, s.Phase, err)
		}
		if st := Next(s); !strings.Contains(st.Message, "skipped") {
			t.Errorf("%s: %s", phase, st.Message)
		}
		if Skip(s, phase, true) == nil {
			t.Error("a second tap skipped again")
		}
		walkOn(t, s, meter.NewSimTV(true), 0)
		if s.End == nil {
			t.Error("didn't finish")
		}
	}
}
