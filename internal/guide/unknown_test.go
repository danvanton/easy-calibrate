package guide

import (
	"testing"

	"github.com/danvanton/easy-calibrate/internal/colorsci"
	"github.com/danvanton/easy-calibrate/internal/patterns"
	"github.com/danvanton/easy-calibrate/internal/session"
)

// readNext takes the reading the guidance asks for, at y nits.
func readNext(t *testing.T, s *session.Session, y float64) session.Reading {
	t.Helper()
	st := Next(s)
	if st.Kind != "read" {
		t.Fatalf("got %s %q, want a reading", st.Kind, st.Title)
	}
	c := colorsci.D65(y)
	return s.AddReading(session.Reading{Phase: st.Phase, Cycle: st.Cycle, Level: st.Patch.Level, XYZ: c, Eval: Evaluate(s, *st.Patch, c)})
}

// Redoing a reading after Contrast was changed leaves the pair from before the
// change incomplete.
func TestRedoAfterContrastChange(t *testing.T) {
	s := session.New(session.Setup{Format: patterns.SDR, Brightness: true, Controls: map[string]float64{"Contrast": 60, "Brightness": 50}}, "")
	readNext(t, s, 100) // white
	r := readNext(t, s, 99)
	if st := Next(s); st.Kind != "adjust" || st.Phase != PhaseContrast {
		t.Fatalf("%+v", st)
	}
	if _, err := s.AddAdjustment("Contrast", 55, true); err != nil {
		t.Fatal(err)
	}
	if err := Redo(s, r.ID); err != nil {
		t.Fatal(err)
	}
	readNext(t, s, 100)
	readNext(t, s, 99) // still clipped
	if st := Next(s); st.Kind != "adjust" || st.Changes[0].To != 50 {
		t.Fatalf("%+v", st)
	}
}

// Contrast goes back to its own old value, not to that of another setting that
// was logged first, and not to a made-up 0 when it wasn't known.
func TestContrastBack(t *testing.T) {
	for _, known := range []bool{true, false} {
		s := session.New(session.Setup{Format: patterns.SDR, Brightness: true}, "")
		if known {
			s.Controls["Contrast"] = 60
		}
		readNext(t, s, 100)
		Next(s) // on to Contrast
		if _, err := s.AddAdjustment("Backlight", 7, false); err != nil {
			t.Fatal(err)
		}
		if _, err := s.AddAdjustment("contrast", 55, false); err != nil {
			t.Fatal(err)
		}
		s.Stops[stopKey(s)] = StopReach
		st := Next(s)
		if known && (len(st.Changes) != 1 || st.Changes[0].To != 60) || !known && len(st.Changes) != 0 {
			t.Errorf("known %v: %+v", known, st)
		}
	}
}

// A Brightness change logged before the app knew the old value.
func TestBrightnessUnknownBefore(t *testing.T) {
	s := session.New(session.Setup{Format: patterns.HDR10, Brightness: true}, "")
	s.Phase = PhaseBrightness
	readNext(t, s, 1.3)
	if _, err := s.AddAdjustment("Brightness", 47, false); err != nil {
		t.Fatal(err)
	}
	readNext(t, s, 0.6)
	st := Next(s)
	if st.Kind != "adjust" || st.Changes[0].From != 47 || st.Changes[0].To < 40 {
		t.Fatalf("%+v", st)
	}
}
