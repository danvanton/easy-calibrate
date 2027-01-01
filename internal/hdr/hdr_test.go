package hdr

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/danvanton/easy-calibrate/internal/colorsci"
)

func measure(s *Sim, plan []Patch) []Reading {
	var out []Reading
	w, _ := s.Open(simKey)
	_ = w.Place()
	full := len(plan) == len(Plan())
	for i := 0; i < len(plan); i++ {
		_ = w.Show(plan[i], 0)
		out = append(out, Reading{Patch: plan[i], XYZ: s.XYZ()})
		if full && i == len(plan)-1 {
			plan = append(plan, more(out)...)
		}
	}
	return out
}

func apply(t *testing.T, s *Sim, opt Options) (before, after Score, c *Correction) {
	t.Helper()
	rs := measure(s, Plan())
	c, err := Solve(rs, opt)
	if err != nil {
		t.Fatal(err)
	}
	d, _ := s.Displays()
	p := Profile{Description: "test", Min: d[0].Min, Peak: c.Peak, Full: c.Full, Primaries: d[0].Primaries, Matrix: c.Matrix, Curves: c.Curves}
	b, err := p.Encode(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Install(simKey, "test.icm", b); err != nil {
		t.Fatal(err)
	}
	if s.loaded == nil {
		t.Fatal("the profile was rejected")
	}
	before, _ = Evaluate(rs)
	after, res := Evaluate(measure(s, CheckPlan()))
	t.Logf("before %+v\nafter  %+v", before, after)
	for _, r := range res {
		t.Logf("%-14s want %7.2f got %7.2f dE %.2f", r.Name, r.Want, r.Got, r.DE)
	}
	return before, after, c
}

func TestPatches(t *testing.T) {
	// 10-bit codes of HDR10 levels that are published widely.
	if c := gray(50).Target().Y; math.Abs(c-92.2) > 0.6 {
		t.Errorf("50%% is %.2f nits", c)
	}
	red := colorPatch(Color, "Red", [3]float64{1, 0, 0}, colorsci.Rec709, 100)
	x, y := red.Target().Chromaticity()
	if math.Abs(x-0.64) > 0.002 || math.Abs(y-0.33) > 0.002 || math.Abs(red.Target().Y-21.26) > 0.2 {
		t.Errorf("red: %.4f %.4f %.2f", x, y, red.Target().Y)
	}
}

func TestCorrectsEverything(t *testing.T) {
	before, after, c := apply(t, NewSim(), Options{Curve: true, Colors: true})
	if before.GrayAvg < 2 || before.ColorAvg < 2 {
		t.Errorf("the demo has nothing to correct: %+v", before)
	}
	if after.GrayAvg > 0.5 || after.GrayMax > 2 || after.ColorAvg > 1 || after.ColorMax > 2 || after.LightAvg > 2.5 {
		t.Errorf("after: %+v", after)
	}
	if c.Peak > before.Peak || c.Peak < 0.75*before.Peak || math.Abs(after.Peak/c.Peak-1) > 0.05 {
		t.Errorf("peak %.0f, promised %.0f, was %.0f", after.Peak, c.Peak, before.Peak)
	}
}

func TestOptions(t *testing.T) {
	// Grays only: the colors' own error stays, and so does the brightness.
	before, after, _ := apply(t, NewSim(), Options{})
	if after.GrayAvg > 0.8 || math.Abs(after.LightAvg-before.LightAvg) > 2 {
		t.Errorf("grays only: %+v, was %+v", after, before)
	}
	if after.ColorAvg < 1 {
		t.Errorf("colors were corrected without being asked: %+v", after)
	}
	before, after, _ = apply(t, NewSim(), Options{Colors: true})
	if after.GrayAvg > 0.8 || after.ColorAvg > 0.5*before.ColorAvg {
		t.Errorf("no curve: %+v, was %+v", after, before)
	}
	s := NewSim()
	apply(t, s, Options{Curve: true, Colors: true, Trim: [3]float64{0, 0, -6}})
	rs := measure(s, []Patch{gray(50)})
	if b := colorsci.RGBBalance(rs[0].XYZ, colorsci.Rec2020); math.Abs(b.B/b.R-0.94) > 0.01 || math.Abs(b.G/b.R-1) > 0.01 {
		t.Errorf("white by eye: %+v", b)
	}
}

// A perfect monitor needs next to no correction.
func TestPerfectMonitor(t *testing.T) {
	s := NewSim()
	s.Panel, s.Gamma, s.Max, s.Noise, s.Black = to2020, [3]float64{1, 1, 1}, vec{1000, 1000, 1000}, 0, 0
	c, err := Solve(measure(s, Plan()), Options{Curve: true, Colors: true})
	if err != nil {
		t.Fatal(err)
	}
	for r := range 3 {
		for k := range 3 {
			if math.Abs(c.Matrix[r][k]-identity[r][k]) > 0.005 {
				t.Errorf("matrix %v", c.Matrix)
			}
		}
		for i, v := range c.Curves[r][:700] {
			if math.Abs(v-float64(i)/1023) > 0.002 {
				t.Fatalf("curve %d at %d: %.4f", r, i, v)
			}
		}
	}
}

func TestRefusesNonsense(t *testing.T) {
	s := NewSim()
	good := measure(s, Plan())
	for name, spoil := range map[string]func(*Reading){
		"meter on the table": func(r *Reading) { r.XYZ = colorsci.D65(0.1) },
		"half the light":     func(r *Reading) { r.XYZ = r.XYZ.Scale(0.3) },
		"not a number":       func(r *Reading) { r.XYZ.X = math.NaN() },
		"slipped for colors": func(r *Reading) {
			if r.Patch.Kind == Color {
				r.XYZ = colorsci.D65(20)
			}
		},
	} {
		rs := append([]Reading(nil), good...)
		for i := range rs {
			spoil(&rs[i])
		}
		if c, err := Solve(rs, Options{Curve: true, Colors: true}); err == nil {
			t.Errorf("%s was accepted: %+v", name, c.Matrix)
		}
	}
	if d := Doubts(good); len(d) != 0 {
		t.Errorf("doubts without a reason: %v", d)
	}
	good[0].XYZ = good[0].XYZ.Scale(1.1)
	if d := Doubts(good); len(d) != 1 {
		t.Errorf("drift not noticed: %v", d)
	}
}

func TestProfileRoundTrip(t *testing.T) {
	p := Profile{Description: "x", Min: 0.055, Peak: 900, Full: 880, Primaries: [4][2]float64{{0.69, 0.3}, {0.22, 0.71}, {0.15, 0.07}, {0.3127, 0.329}},
		Matrix: [3][3]float64{{1, 0.1, -0.2}, {0.3, 0.9, 0}, {0, 0.05, 1.1}}, Curves: [3][]float64{{0, 0.4, 1}, {0, 0.5, 0.75}, {0, 0.6, 1}}}
	b, err := p.Encode(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if int(be.Uint32(b)) != len(b) {
		t.Error("wrong size in the header")
	}
	q, err := ParseProfile(b)
	if err != nil {
		t.Fatal(err)
	}
	near := func(a, b float64) bool { return math.Abs(a-b) < 2e-4 }
	ok := near(q.Min, p.Min) && near(q.Peak, 900) && near(q.Full, 880) && !q.Neutral()
	for i := range 3 {
		for j := range 3 {
			ok = ok && near(p.Matrix[i][j], q.Matrix[i][j]) && near(p.Curves[i][j], q.Curves[i][j])
		}
	}
	for i := range 4 {
		ok = ok && near(p.Primaries[i][0], q.Primaries[i][0]) && near(p.Primaries[i][1], q.Primaries[i][1])
	}
	if !ok {
		t.Errorf("wrote %+v, read %+v", p, q)
	}
	for i := range b { // damaged files must not crash it
		c := append([]byte(nil), b...)
		c[i] ^= 0xff
		_, _ = ParseProfile(c)
		_, _ = ParseProfile(b[:i])
	}
	p.Full = 910 // Windows ignores this one without saying so
	if _, err := p.Encode(time.Now()); err == nil {
		t.Error("full screen brighter than the peak was accepted")
	}
}

func TestLocalDimming(t *testing.T) {
	s := NewSim()
	s.Dimming = 5
	rs := measure(s, Plan())
	if err := Check(rs); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(Doubts(rs), " "), "Local dimming") {
		t.Error("no note about local dimming")
	}
	before, after, _ := apply(t, s, Options{Curve: true, Colors: true})
	if after.Total() >= before.Total() || after.GrayAvg > 1.5 || after.ColorAvg > 1.5 {
		t.Errorf("before %+v, after %+v", before, after)
	}
}

// The same gray is darker after a bright patch than after a dark one.
func TestBrightnessDependsOnBefore(t *testing.T) {
	s := NewSim()
	s.Lasting = 0.18
	d := strings.Join(Doubts(measure(s, Plan())), " ")
	if !strings.Contains(d, "after something darker") || strings.Contains(d, "warm up") {
		t.Errorf("notes: %s", d)
	}
	_, after, c := apply(t, s, Options{Curve: true, Colors: true})
	if after.GrayAvg > 1 || after.ColorAvg > 1.5 || after.LightAvg > 3 {
		t.Errorf("after %+v", after)
	}
	if y := c.Matrix.apply(fromXYZ(colorsci.D65(1)))[1]; math.Abs(y-1) > 1e-9 {
		t.Errorf("the matrix changes white's brightness: %f", y)
	}
}

// Monitors that jump to full brightness between two steps of the plan, as an
// AORUS FV43U does at about 76 %.
func TestTopIsNeutral(t *testing.T) {
	for name, c := range map[string]struct {
		jump  float64
		boost bool
		peak  float64 // at least
	}{
		"soft": {0, false, 850}, "light behind": {0.765, true, 780}, "each channel": {0.765, false, 450},
	} {
		s := NewSim()
		s.Jump, s.Boost = c.jump, c.boost
		rs := measure(s, Plan())
		if n := len(rs) - len(Plan()); n > kneeSteps+topTries+nearSteps*nearTries {
			t.Errorf("%s: %d extra readings", name, n)
		}
		for _, r := range rs[len(Plan()):] {
			t.Logf("%s: %v %.0f nits", r.Patch.Name, r.Patch.RGB, r.XYZ.Y)
		}
		// A gray right at the jump can't be had exactly, so the worst may be off.
		_, after, fix := apply(t, s, Options{Curve: true, Colors: true})
		if after.GrayMax > 3.5 || after.GrayAvg > 1 || after.Peak < c.peak || math.Abs(after.Peak/fix.Peak-1) > 0.06 {
			t.Errorf("%s: limited %v, promised %.0f nits, after %+v", name, fix.Limited, fix.Peak, after)
		}
	}
}
