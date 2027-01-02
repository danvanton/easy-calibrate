package guide

import (
	"testing"

	"github.com/danvanton/easy-calibrate/internal/colorsci"
	"github.com/danvanton/easy-calibrate/internal/patterns"
	"github.com/danvanton/easy-calibrate/internal/session"
)

// hisenseGrays are the grays of the first Hisense in HDR when its fine-tuning
// started, as luminance and balance, with 20-point controls that did nothing.
var hisenseGrays = map[float64][4]float64{
	100: {1097, 94.3, 102.2, 99.7}, 90: {1078.2, 94.3, 102.1, 100.6}, 80: {1000, 99.1, 100.4, 99.6}, 70: {508.3, 100, 99.9, 101.3},
	60: {212.9, 100.6, 99.9, 99}, 50: {84.8, 101.5, 99.6, 98.4}, 40: {30.6, 102.1, 99.2, 99.6}, 30: {10.64, 101.1, 100.3, 92.4},
	20: {2.93, 103.7, 100, 82.9}, 10: {0.413, 126.7, 96.5, 21.5},
}

// Controls that do nothing are noticed soon. That session took 25 readings
// and 23 changes for the same grays, and left Red at 5 and Blue at 20 where
// they had done nothing.
func TestFineTuningWithoutEffect(t *testing.T) {
	// Each reading differs a little, as the real ones did.
	wobble := []float64{0, 0.2, -0.2, 0.1, -0.1, 0.3, -0.3}
	for start := range wobble {
		s := session.New(session.Setup{TV: "Hisense 55U8H", Format: patterns.HDR10, Level: session.Thorough}, "")
		s.Phase = PhaseFineAsk
		if err := ChooseFine(s, 20); err != nil {
			t.Fatal(err)
		}
		if s.Phase == PhaseFindAsk {
			if err := ChooseFinder(s, false); err != nil {
				t.Fatal(err)
			}
		}
		n := start
		for range 200 {
			st := Next(s)
			if _, fine := phaseLevel(st.Phase); !fine {
				break
			}
			switch st.Kind {
			case "read":
				g := hisenseGrays[st.Patch.Level]
				var rgb [3]float64
				for i := range rgb {
					n++
					rgb[i] = g[0] * (g[i+1] + wobble[n%len(wobble)]) / 100
				}
				c := colorsci.RGBToXYZ(rgb, Gamut(s))
				s.AddReading(session.Reading{Phase: st.Phase, Cycle: st.Cycle, Level: st.Patch.Level, XYZ: c, Eval: Evaluate(s, *st.Patch, c)})
			case "adjust":
				apply(t, s, nil, st)
			default:
				t.Fatalf("%+v", st)
			}
		}
		t.Logf("%d readings, %d changes, %v", len(s.Readings), len(s.Adjustments), s.Stops)
		if len(s.Readings) > 18 || len(s.Adjustments) > 16 {
			t.Errorf("%d readings and %d changes, for nothing", len(s.Readings), len(s.Adjustments))
			for _, a := range s.Adjustments {
				t.Logf("%s %s %v -> %v", a.Phase, a.Control, a.Before, a.After)
			}
		}
		if s.Stops["fine:100/1"] != StopDead || s.Stops["fine:90/1"] != StopPeak {
			t.Errorf("stops %v", s.Stops)
		}
		for c, v := range s.Controls {
			if v < -2 || v > 2 {
				t.Errorf("%s left at %v", c, v)
			}
		}
	}
}
