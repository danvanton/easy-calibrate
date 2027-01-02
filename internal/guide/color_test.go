package guide

import (
	"strings"
	"testing"

	"github.com/danvanton/easy-calibrate/internal/colorsci"
	"github.com/danvanton/easy-calibrate/internal/meter"
	"github.com/danvanton/easy-calibrate/internal/patterns"
	"github.com/danvanton/easy-calibrate/internal/session"
)

func colorDE(s *session.Session, phase, color string) float64 {
	for i := len(s.Readings) - 1; i >= 0; i-- {
		if r := s.Readings[i]; r.Phase == phase && r.Color == color {
			return r.Eval.DE
		}
	}
	return -1
}

func TestColorsReachTarget(t *testing.T) {
	for _, f := range []patterns.Format{patterns.SDR, patterns.HDR10} {
		for _, level := range []session.Level{session.Quick, session.Thorough} {
			s, steps := walk(t, session.Setup{Format: f, Level: level, BeforeSweep: true, Color: true}, meter.NewSimTV(f == patterns.HDR10))
			for _, c := range patterns.ColorNames {
				before, after := colorDE(s, PhaseBefore, c), colorDE(s, PhaseSweep, c)
				n := len(s.PhaseAdjustments(ColorPhase(c), 1))
				t.Logf("%s %s %s: %.2f -> %.2f in %d changes (%s)", f, level, c, before, after, n, s.Stops[ColorPhase(c)+"/1"])
				if after < 0 || after >= 3 || (before >= 3 && after >= before) {
					t.Errorf("%s %s %s: %.2f -> %.2f", f, level, c, before, after)
				}
				if n > MaxAdjustments {
					t.Errorf("%s %s %s took %d changes", f, level, c, n)
				}
			}
			if last := steps[len(steps)-2]; last.Phase != PhaseSweep || last.Patch.Color != "Yellow" {
				t.Errorf("last reading was %+v, want yellow in the final sweep", last.Patch)
			}
			// Quick stops just under 3, so noise can put the sweep just over.
			if d := finalDE(s, 80); d >= 3.3 {
				t.Errorf("80%% gray ended at %.2f", d)
			}
		}
	}
}

// Hue turns the other way on some TVs; the app has to notice and reverse.
func TestLearnsHueDirection(t *testing.T) {
	for _, dir := range []float64{0.7, -0.7} {
		tv := meter.NewSimTV(false)
		tv.ColorErr = map[string]colorsci.LCh{"Red": {H: 9}}
		tv.ColorStep["Red"] = [3]colorsci.LCh{{H: dir}, {C: 0.9}, {L: 0.5}}
		s, _ := walk(t, session.Setup{Format: patterns.SDR, Color: true}, tv)
		if got := s.Response["Red Hue"].H; got*dir <= 0 {
			t.Errorf("step %v: learned %v per click", dir, got)
		}
		if d := colorDE(s, PhaseSweep, "Red"); d >= 3 {
			t.Errorf("step %v: red ended at %.2f", dir, d)
		}
	}
}

// A color outside the panel's gamut can't be fixed: the app must give up
// without a long chase, and leave it no worse than it found it.
func TestUnreachableColorStops(t *testing.T) {
	tv := meter.NewSimTV(true)
	tv.ColorErr = map[string]colorsci.LCh{}
	p, _ := session.New(session.Setup{Format: patterns.HDR10, Color: true}, "").ColorPatch("Green")
	full := colorsci.ToLab(p.Rel, colorsci.D65(1)).LCh().C
	tv.MaxChroma = map[string]float64{"Green": full * 0.75}
	s, _ := walk(t, session.Setup{Format: patterns.HDR10, Color: true, BeforeSweep: true}, tv)
	before, after := colorDE(s, PhaseBefore, "Green"), colorDE(s, PhaseSweep, "Green")
	n := len(s.PhaseAdjustments(ColorPhase("Green"), 1))
	t.Logf("%.2f -> %.2f in %d changes (%s)", before, after, n, s.Stops["color:Green/1"])
	if before < 3 {
		t.Fatalf("green should start out of target, got %.2f", before)
	}
	if after > before+0.3 || n > 8 {
		t.Errorf("green %.2f -> %.2f in %d changes", before, after, n)
	}
	if got := s.Stops["color:Green/1"]; got != StopReach {
		t.Errorf("stop %q, want %q", got, StopReach)
	}
}

// Controls that do nothing (locked in this picture mode) must not loop.
func TestDeadControlsStop(t *testing.T) {
	tv := meter.NewSimTV(false)
	for c := range tv.ColorStep {
		tv.ColorStep[c] = [3]colorsci.LCh{}
	}
	s, _ := walk(t, session.Setup{Format: patterns.SDR, Color: true}, tv)
	for _, c := range patterns.ColorNames {
		if n := len(s.PhaseAdjustments(ColorPhase(c), 1)); n > 6 {
			t.Errorf("%s: %d changes with dead controls", c, n)
		}
	}
}

func TestRestoresBestValues(t *testing.T) {
	s := session.New(session.Setup{Format: patterns.SDR, Color: true}, "")
	s.Phase = ColorPhase("Red")
	add := func(de float64) {
		s.AddReading(session.Reading{Color: "Red", Level: 75, Eval: session.Eval{DE: de}})
	}
	add(5)
	s.AddAdjustment("Red Hue", -3, true)
	add(3.5)
	s.AddAdjustment("Red Hue", -6, true)
	add(4)
	s.AddAdjustment("Red Saturation", 2, true)
	add(5)
	s.Stops["color:Red/1"] = StopReach
	for i := 0; i < 2; i++ {
		st := Next(s)
		if st.Kind != "adjust" || st.Phase != ColorPhase("Red") {
			t.Fatalf("step %d: %+v", i, st)
		}
		if ReadsNext(s, st) {
			t.Error("red is done, so no reading of it follows")
		}
		s.AddAdjustment(st.Suggestion.Control, st.Suggestion.To, true)
	}
	if s.Controls["Red Hue"] != -3 || s.Controls["Red Saturation"] != 0 {
		t.Fatalf("controls %v", s.Controls)
	}
	if st := Next(s); st.Phase != ColorPhase("Green") {
		t.Fatalf("next step %+v", st)
	}
}

func TestSkip(t *testing.T) {
	s := session.New(session.Setup{Format: patterns.SDR, Color: true}, "")
	s.Phase = PhaseGain
	if Skip(s, ColorPhase("Red"), false) == nil {
		t.Fatal("skipped the grayscale")
	}
	s.Phase = ColorPhase("Red")
	if err := Skip(s, ColorPhase("Red"), false); err != nil || s.Phase != ColorPhase("Green") {
		t.Fatalf("phase %s, %v", s.Phase, err)
	}
	if Skip(s, ColorPhase("Red"), false) == nil {
		t.Fatal("a repeated skip must be refused")
	}
	if err := Skip(s, ColorPhase("Green"), true); err != nil || s.Phase != PhaseSweep {
		t.Fatalf("phase %s, %v", s.Phase, err)
	}
	if s.Stops["color:Yellow/1"] != StopSkipped {
		t.Fatalf("stops %v", s.Stops)
	}
}

func TestPerfectColorScoresZero(t *testing.T) {
	for _, f := range []patterns.Format{patterns.SDR, patterns.HDR10} {
		s := session.New(session.Setup{Format: f, Color: true}, "")
		// A TV that tracks 10 % too bright: that is not a color error.
		s.AddReading(session.Reading{Phase: PhaseBefore, Level: patterns.ColorLevel(f), Color: patterns.ColorWhite, XYZ: colorsci.D65(110)})
		for _, p := range s.ColorPlan()[1:] {
			e := Evaluate(s, p, p.Rel.Scale(110))
			if e.DE > 1e-6 || !strings.Contains(describeColor(p.Color, e), "close") {
				t.Errorf("%s %s: %+v", f, p.Color, e)
			}
		}
	}
}

// Magenta's Brightness stopped doing anything at 4 on a Hisense 55U8H, and the
// app went on to 5, 7 and 10. These are its readings (SDR, 2027-01-01).
func TestColorControlRunsOut(t *testing.T) {
	s := session.New(session.Setup{Format: patterns.SDR, Color: true, Level: session.Thorough}, "")
	read := func(color string, x colorsci.XYZ) {
		s.Phase = ColorPhase(color)
		p, _ := s.ColorPatch(color)
		s.AddReading(session.Reading{Phase: s.Phase, Cycle: 1, Level: p.Level, Color: color, XYZ: x, Eval: Evaluate(s, p, x)})
	}
	s.AddReading(session.Reading{Phase: PhaseWhite, Level: 100, XYZ: colorsci.XYZ{X: 360.6, Y: 395.6, Z: 433.1}})
	read("White", colorsci.XYZ{X: 190.6, Y: 200.8, Z: 217.2})
	read("Magenta", colorsci.XYZ{X: 98.87, Y: 40.67, Z: 179.1})
	for _, m := range []struct {
		control string
		to      float64
		x       colorsci.XYZ
	}{
		{"Magenta Brightness", 1, colorsci.XYZ{X: 122.6, Y: 51.08, Z: 223.4}},
		{"Magenta Saturation", -5, colorsci.XYZ{X: 82.49, Y: 35.77, Z: 147.7}},
		{"Magenta Brightness", 3, colorsci.XYZ{X: 107, Y: 47.68, Z: 189.9}},
		{"Magenta Brightness", 4, colorsci.XYZ{X: 110.9, Y: 49.93, Z: 195.6}},
		{"Magenta Brightness", 5, colorsci.XYZ{X: 111, Y: 49.95, Z: 195.7}},
	} {
		Next(s)
		if _, err := s.AddAdjustment(m.control, m.to, true); err != nil {
			t.Fatal(err)
		}
		read("Magenta", m.x)
	}
	for i := 0; s.Phase == ColorPhase("Magenta"); i++ {
		st := Next(s)
		if i > 20 {
			t.Fatal("doesn't end")
		}
		if st.Kind == "read" && st.Patch.Color == "Magenta" { // nothing else helps either
			read("Magenta", colorsci.XYZ{X: 110.9, Y: 49.93, Z: 195.6})
			continue
		}
		for _, c := range st.Changes {
			if c.Control == "Magenta Brightness" && c.To > 4 {
				t.Errorf("still asks for %s", c.Text)
			}
			if _, err := s.AddAdjustment(c.Control, c.To, true); err != nil {
				t.Fatal(err)
			}
		}
	}
	if v := s.Controls["Magenta Brightness"]; v != 4 {
		t.Errorf("Magenta Brightness ends at %v, want 4, where it stopped doing anything", v)
	}
}
