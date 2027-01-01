package guide

import (
	"math"
	"testing"

	"github.com/danvanton/easy-calibrate/internal/colorsci"
	"github.com/danvanton/easy-calibrate/internal/patterns"
	"github.com/danvanton/easy-calibrate/internal/session"
)

// aorus gives the light of an AORUS FV43U's white (linear RGB, nits) at any
// Green and Blue from 100 down, with Red at 100. It is interpolated from the
// 2027-01-01 session, and carried on evenly below the lowest values tried.
func aorus(green, blue float64) colorsci.XYZ {
	in := func(at float64, ps ...[2]float64) float64 {
		i := 1
		for i < len(ps)-1 && at < ps[i][0] {
			i++
		}
		a, b := ps[i-1], ps[i]
		return a[1] + (b[1]-a[1])*(at-a[0])/(b[0]-a[0])
	}
	r := in(green, [2]float64{100, 0}, [2]float64{95, .0056}, [2]float64{93, .024}, [2]float64{90, .048}, [2]float64{88, .065}, [2]float64{86, .0755}) +
		in(blue, [2]float64{100, 0}, [2]float64{95, .006}, [2]float64{91, .008})
	g := in(green, [2]float64{100, 0}, [2]float64{95, -.0134}, [2]float64{93, -.05}, [2]float64{90, -.106}, [2]float64{88, -.146}, [2]float64{86, -.181}) +
		in(blue, [2]float64{100, 0}, [2]float64{95, -.009}, [2]float64{91, -.012})
	b := in(green, [2]float64{100, 0}, [2]float64{95, .044}, [2]float64{90, .052}, [2]float64{86, .0545}) +
		in(blue, [2]float64{100, 0}, [2]float64{95, -.104}, [2]float64{93, -.143}, [2]float64{91, -.18})
	return colorsci.RGBToXYZ([3]float64{267.8 * math.Exp(r), 346 * math.Exp(g), 346.7 * math.Exp(b)}, colorsci.Rec709)
}

// Green hardly reacts at the top of its range. That mustn't make the next
// change far too big, as it did in the real session (100, 95, 86, 93, 90).
func TestUnevenControl(t *testing.T) {
	s := session.New(session.Setup{Monitor: true, Format: patterns.SDR}, "")
	s.AddReading(session.Reading{Phase: PhaseWhite, Cycle: 1, Level: 100, XYZ: aorus(100, 100)})
	s.GainLevel, s.Phase, s.Cycle = 100, PhaseGain, 1
	for i := 0; i < 40; i++ {
		st := Next(s)
		if st.Phase != PhaseGain {
			break
		}
		if st.Kind == "adjust" {
			apply(t, s, nil, st)
			continue
		}
		c := aorus(s.Controls["Green"], s.Controls["Blue"])
		r := session.Reading{Phase: PhaseGain, Cycle: 1, Level: 100, XYZ: c, Eval: Evaluate(s, s.Patch(100), c)}
		t.Logf("Green %v Blue %v: %.2f", s.Controls["Green"], s.Controls["Blue"], r.Eval.DE)
		s.AddReading(r)
	}
	if s.Controls["Red"] != 100 {
		t.Fatalf("Red %v: not in the measurements", s.Controls["Red"])
	}
	rs := s.PhaseReadings(PhaseGain, 1)
	for i := 1; i < len(rs); i++ {
		if rs[i].Eval.DE > rs[i-1].Eval.DE {
			t.Errorf("change %d made it worse: %.2f to %.2f", i, rs[i-1].Eval.DE, rs[i].Eval.DE)
		}
	}
	if de := rs[len(rs)-1].Eval.DE; de >= Goal(s) {
		t.Errorf("ended at %.2f (%v)", de, s.Stops)
	}
	if n := len(s.Adjustments); n >= 9 { // what the real session took
		t.Errorf("%d changes", n)
	}
}

// Between values already tried the app goes by what they measured, and a
// single weak change is only held back while no other color says otherwise.
func TestCurve(t *testing.T) {
	s := gainSession()
	move := func(to, green float64) {
		s.AddAdjustment("Green Gain", to, true)
		readBalance(s, 100, green, 100)
		learn(s, PhaseGain, 1)
	}
	readBalance(s, 100, 120, 100)
	move(-5, 118)
	c := curveOf(s, "Green Gain")
	if !c.unproven(-6) || c.unproven(-3) {
		t.Errorf("unproven: %v", c)
	}
	move(-10, 100)
	c = curveOf(s, "Green Gain")
	if c.unproven(-11) {
		t.Errorf("two changes: %v", c)
	}
	// From -10 halfway back to -5, whatever the average per click is.
	if got, want := c.factor(-10, -7.5, 1), math.Sqrt(1.18); math.Abs(got-want) > 0.001 {
		t.Errorf("between: %.4f, want %.4f", got, want)
	}
	if got := c.factor(-10, -12, 2); math.Abs(got-0.96) > 0.001 {
		t.Errorf("beyond: %.4f, want 0.96", got)
	}
	gains := phaseControls(s, PhaseGain)
	delete(s.Sensitivity, "Green Gain")
	if v := couldBe(s, gains, "Red Gain", 0.4); math.Abs(v-1.2) > 1e-9 {
		t.Errorf("weak: %v, want 1.2", v)
	}
	s.Sensitivity["Green Gain"] = 0.45
	if v := couldBe(s, gains, "Red Gain", 0.4); v != 0.45 {
		t.Errorf("another color is as weak: %v, want 0.45", v)
	}
}
