package guide

import (
	"strings"
	"testing"

	"github.com/danvanton/easy-calibrate/internal/colorsci"
	"github.com/danvanton/easy-calibrate/internal/meter"
	"github.com/danvanton/easy-calibrate/internal/patterns"
	"github.com/danvanton/easy-calibrate/internal/session"
)

// firstSDR is the start of the first SDR session on a real U8H, where the app
// asked for Brightness 37. Everything up to the middle gray was too light
// because Gamma was, with black fine. The 40 % and 60 to 90 % readings are filled in.
func firstSDR(t *testing.T) *session.Session {
	t.Helper()
	s := session.New(session.Setup{Format: patterns.SDR, BeforeSweep: true, Brightness: true,
		Settings: map[string]string{"Gamma / ST.2084": "BT.1886"},
		Controls: map[string]float64{session.Brightness: 50, session.Contrast: 50}}, "")
	y := map[float64]float64{0: 0, 10: 5.7, 20: 18.2, 30: 41.9, 40: 76, 50: 118.7, 60: 171, 70: 233, 80: 304, 90: 385, 100: 475}
	for Next(s); s.Phase == PhaseBefore; {
		st := Next(s)
		if st.Phase != PhaseBefore {
			break
		}
		readWith(s, st, colorsci.D65(y[st.Patch.Level]))
	}
	return s
}

func TestGammaBeforeBrightness(t *testing.T) {
	s := firstSDR(t)
	st := Next(s)
	if st.Kind != "pick" || st.Phase != PhaseGamma || !strings.Contains(st.Changes[0].Text, "darker") {
		t.Fatalf("want a darker Gamma, got %+v", st)
	}
	if _, err := s.AddChoice(session.Gamma, "2.4", false); err != nil {
		t.Fatal(err)
	}
	if st = Next(s); st.Kind != "read" || st.Patch.Level != 50 {
		t.Fatalf("after the change: %+v", st)
	}
	readWith(s, st, colorsci.D65(92))
	// With Gamma right, 10 % is too, so Brightness stays.
	if st = Next(s); st.Phase != PhaseBrightness || st.Patch.Level != 10 {
		t.Fatalf("after Gamma: %+v", st)
	}
	readWith(s, st, colorsci.D65(1.95))
	if st = Next(s); st.Phase != PhasePeak || s.Controls[session.Brightness] != 50 {
		t.Fatalf("after Brightness: %+v", st)
	}
	if s.Setup.Settings["Gamma / ST.2084"] != "2.4" || s.Start.Settings["Gamma / ST.2084"] != "BT.1886" {
		t.Errorf("settings %v, start %v", s.Setup.Settings, s.Start.Settings)
	}
}

// Even with Gamma left alone, Brightness isn't sent to 37.
func TestBrightnessStaysNearStart(t *testing.T) {
	s := firstSDR(t)
	Next(s)
	if err := Skip(s, PhaseGamma, true); err != nil {
		t.Fatal(err)
	}
	for _, y := range []float64{5.7, 4.5, 3.9} {
		readWith(s, Next(s), colorsci.D65(y))
		if st := Next(s); st.Kind == "adjust" {
			apply(t, s, nil, st)
		}
	}
	if v := s.Controls[session.Brightness]; v != 45 || s.Stops["brightness/1"] != StopFar || s.Phase != PhasePeak {
		t.Errorf("Brightness %v, stops %v, phase %s", v, s.Stops, s.Phase)
	}
}

func TestGammaOnSimulatedTV(t *testing.T) {
	menu := map[string]float64{"BT.1886": 2.0, "2.2": 2.05, "2.4": 2.35, "2.6": 2.5}
	light := map[string]float64{"BT.1886": 2.0, "2.2": 1.8, "2.4": 1.9, "2.6": 1.7}
	for _, c := range []struct {
		name             string
		format           patterns.Format
		gammas           map[string]float64
		before           bool
		bright, contrast float64
		want             string
	}{
		{"found", patterns.SDR, menu, true, 47, 50, "2.4"},
		{"no before sweep", patterns.SDR, menu, false, 47, 50, "2.4"},
		{"after Contrast", patterns.SDR, menu, true, 47, 60, "2.4"},
		{"no better choice", patterns.SDR, light, true, 47, 50, "BT.1886"},
		{"already right", patterns.SDR, nil, true, 47, 50, "BT.1886"},
		{"only Brightness is off", patterns.SDR, nil, true, 52, 50, "BT.1886"},
		{"HDR", patterns.HDR10, menu, true, 50, 50, "BT.1886"},
	} {
		tv := meter.NewSimTV(c.format == patterns.HDR10)
		tv.Black, tv.Gammas, tv.Gamma, tv.Bright, tv.Contrast = 0, c.gammas, "BT.1886", c.bright, c.contrast
		s := session.New(session.Setup{Format: c.format, BeforeSweep: c.before, Brightness: true, Settings: map[string]string{"Gamma": "BT.1886"},
			Controls: map[string]float64{session.Brightness: c.bright, session.Contrast: c.contrast}}, "")
		steps := walkOn(t, s, tv, 0)
		if tv.Gamma != c.want || s.Choice(session.Gamma) != c.want || s.End.Settings["Gamma"] != c.want {
			t.Errorf("%s: Gamma %q, app has %q, want %q (stops %v)", c.name, tv.Gamma, s.Choice(session.Gamma), c.want, s.Stops)
		}
		low := 46.0
		if c.name == "no better choice" {
			low = 42 // Brightness makes up for a little of it
		}
		if tv.Bright < low || tv.Bright > 48 {
			t.Errorf("%s: Brightness %v (stops %v)", c.name, tv.Bright, s.Stops)
		}
		for _, st := range steps {
			if c.format == patterns.HDR10 && st.Phase == PhaseGamma {
				t.Errorf("%s: %+v", c.name, st)
			}
		}
	}
}

// A very bright SDR white is the user's choice: a note, not a warning.
func TestBrightNote(t *testing.T) {
	for _, c := range []struct {
		format patterns.Format
		y      float64
		note   bool
	}{{patterns.SDR, 565, true}, {patterns.SDR, 200, false}, {patterns.HDR10, 1000, false}} {
		s := session.New(session.Setup{Format: c.format, BeforeSweep: true}, "")
		st := Next(s)
		if w := PatternWarning(s, *st.Patch, colorsci.D65(c.y)); w != "" {
			t.Errorf("warning %q", w)
		}
		readWith(s, st, colorsci.D65(c.y))
		if n := BrightNote(s); (n != "") != c.note {
			t.Errorf("%s at %v nits: %q", c.format, c.y, n)
		}
		readWith(s, Next(s), colorsci.D65(0))
		if n := BrightNote(s); n != "" {
			t.Errorf("still there after the next reading: %q", n)
		}
	}
}

// lookedAt is a guided setup where BT1886 measured 79 of 402 nits, as on a
// Hisense 55U8H, and the question is how light the picture should be.
func lookedAt() *session.Session {
	s := session.New(session.Setup{TV: "Hisense 55U8H", Format: patterns.SDR, Guided: true}, "")
	s.Note(session.Gamma, "BT1886")
	s.Setup.PictureMode = "FILMMAKER MODE"
	s.Setup.Preset = "Warm1"
	for _, p := range prepPlan(s) {
		if p == prepLook {
			break
		}
		s.Stops[prepKey(p)] = prepDone
	}
	s.AddReading(session.Reading{Phase: prepBacklight, Cycle: 1, Level: 100, XYZ: colorsci.XYZ{X: 364.5, Y: 402.2, Z: 426.6}, Choice: "Warm1"})
	s.AddReading(session.Reading{Phase: prepLook, Cycle: 1, Level: 50, XYZ: colorsci.XYZ{X: 74.1, Y: 78.65, Z: 86.59}, Choice: "BT1886"})
	s.Phase = prepLook
	return s
}

// The first user who picked another target never saw a place to change Gamma,
// because the TV was within 15 % of it already, and the app didn't say so.
func TestSaysToLeaveGamma(t *testing.T) {
	answer := func(s *session.Session, action, value string) Step {
		t.Helper()
		if err := AnswerPrep(s, PrepAnswer{Phase: s.Phase, Action: action, Value: value}); err != nil {
			t.Fatal(err)
		}
		return Next(s)
	}
	s := lookedAt()
	st := answer(s, "2.2", "")
	if st.Phase != prepGamma || st.Title != "Leave Gamma on BT1886" || !strings.Contains(st.Message, "10% too dark for gamma 2.2") || len(st.Prep.Actions) != 2 || !st.Prep.Actions[0].Primary || st.Prep.Actions[0].ID != "keep" {
		t.Fatalf("%+v %+v", st, st.Prep)
	}
	if st := answer(s, "keep", ""); st.Phase != prepLevels {
		t.Errorf("after leaving it: %+v", st)
	}
	s = lookedAt()
	answer(s, "2.2", "")
	if st := answer(s, "try", "2.2"); st.Phase != prepGamma || st.Title != "Measure 2.2" {
		t.Errorf("trying another: %+v", st)
	}
	// Keeping the look asks for nothing, and neither does its own standard.
	for _, a := range []string{"keep"} {
		if st := answer(lookedAt(), a, ""); st.Phase != prepLevels {
			t.Errorf("%s: %+v", a, st)
		}
	}
}
