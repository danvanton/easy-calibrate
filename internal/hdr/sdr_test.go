package hdr

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/danvanton/easy-calibrate/internal/colorsci"
)

func sdrRun(t *testing.T, s *Sim, opt Options) State {
	t.Helper()
	r := runner(t, s, t.TempDir())
	must(t, r.Begin(simKey, opt.Gamma, SimMeter{Sim: s}))
	must(t, r.Measure())
	if st := wait(t, r); st.Phase != Review || st.Error != "" || len(st.Notes) > 0 {
		t.Fatalf("after measuring: %s %q %v", st.Phase, st.Error, st.Notes)
	}
	must(t, r.Apply(opt))
	st := wait(t, r)
	if st.Phase != Done || st.Error != "" {
		t.Fatalf("after correcting: %s %q", st.Phase, st.Error)
	}
	for _, x := range st.AfterResult {
		t.Logf("%-12s want %6.2f got %6.2f dE %.2f", x.Name, x.Want, x.Got, x.DE)
	}
	t.Logf("before %+v\nafter %+v", *st.BeforeScore, *st.AfterScore)
	if d, _ := s.Displays(); math.Abs(d[0].Peak-st.AfterScore.Peak) > 3 {
		t.Errorf("promised %.0f nits, got %.0f", d[0].Peak, st.AfterScore.Peak)
	}
	must(t, r.UndoNow(simKey))
	if s.current != "" || len(s.profiles) != 0 || s.loaded != nil {
		t.Errorf("not as it was: %q, %d profiles", s.current, len(s.profiles))
	}
	return st
}

func TestSDR(t *testing.T) {
	for _, gamma := range []string{Gamma22, Gamma24, GammaSRGB} {
		for _, plain := range []bool{false, true} {
			s := NewSDRSim()
			s.Plain22 = plain
			st := sdrRun(t, s, Options{Curve: true, Colors: true, Gamma: gamma})
			if a := st.AfterScore; a.GrayAvg > 0.5 || a.GrayMax > 1 || a.LightAvg > 1.5 || a.ColorAvg > 1.5 {
				t.Errorf("gamma %s, plain %v: %+v", gamma, plain, *a)
			}
		}
	}
}

func TestSDROptions(t *testing.T) {
	// The monitor's own strong colors and its curve stay.
	st := sdrRun(t, NewSDRSim(), Options{Gamma: Gamma22})
	if a, b := st.AfterScore, st.BeforeScore; a.GrayAvg > 0.5 || a.ColorAvg < 2 || math.Abs(a.LightAvg-b.LightAvg) > 2 {
		t.Errorf("grays only: %+v, was %+v", *a, *b)
	}
}

func TestSDRNeedsHDROff(t *testing.T) {
	for _, s := range []*Sim{NewSim(), NewSDRSim()} {
		r := NewRunner(s, !s.sdr, "")
		if err := r.Begin(simKey, Gamma22, SimMeter{Sim: s}); err == nil || !strings.Contains(err.Error(), "HDR is") {
			t.Errorf("began in the wrong mode: %v", err)
		}
	}
}

func TestSDRRefuses(t *testing.T) {
	s := NewSDRSim()
	good := measure(s, sdrPlan())
	for name, spoil := range map[string]func(*Reading){
		"meter on the table": func(r *Reading) { r.XYZ = colorsci.D65(0.1) },
		"dynamic contrast":   func(r *Reading) { r.XYZ = colorsci.D65(200 - r.Patch.Level) },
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
		if _, err := sdrSolve(rs, Options{Curve: true, Colors: true, Gamma: Gamma22}); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

// What programs that manage color themselves read from the profile.
func TestSDRProfileIsProperICC(t *testing.T) {
	p := &Profile{Min: 0.2, Peak: 250, Full: 250, Primaries: srgbPrimaries, Matrix: identity, SDR: true, Gamma: GammaSRGB}
	b, err := p.Encode(time.Now())
	must(t, err)
	got, err := ParseProfile(b)
	must(t, err)
	// The well-known sRGB primaries after adapting to D50.
	for i, want := range [][2]float64{{0.6484, 0.3309}, {0.3212, 0.5979}, {0.1559, 0.0660}, {0.3457, 0.3585}} {
		if g := got.Primaries[i]; math.Abs(g[0]-want[0]) > 0.0006 || math.Abs(g[1]-want[1]) > 0.0006 {
			t.Errorf("primary %d: %v, want %v", i, g, want)
		}
	}
	if !strings.Contains(string(b), "para") {
		t.Error("no sRGB curve")
	}
}
