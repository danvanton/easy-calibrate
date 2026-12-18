package guide

import (
	"context"
	"testing"

	"github.com/danvanton/easy-calibrate/internal/meter"
	"github.com/danvanton/easy-calibrate/internal/patterns"
	"github.com/danvanton/easy-calibrate/internal/session"
)

// walk drives a whole session against the simulated TV, doing exactly what
// the guidance says, and returns the session.
func walk(t *testing.T, setup session.Setup, tv *meter.SimTV) (*session.Session, []Step) {
	t.Helper()
	s := session.New(setup, "")
	m := &meter.SimMeter{TV: tv}
	var steps []Step
	for i := 0; i < 400; i++ {
		st := Next(s)
		steps = append(steps, st)
		switch st.Kind {
		case "done":
			return s, steps
		case "read":
			tv.Show(st.Patch.Signal)
			r, err := m.Read(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			s.AddReading(session.Reading{Level: st.Patch.Level, XYZ: r.XYZ, Raw: r.Raw, Time: r.Time,
				Eval: Evaluate(s, st.Patch.Level, r.XYZ)})
		case "adjust":
			sg := st.Suggestion
			if _, err := s.AddAdjustment(sg.Control, sg.To, true); err != nil {
				t.Fatal(err)
			}
			tv.Adjust(sg.Control, sg.Delta)
		default:
			t.Fatalf("unexpected step %+v", st)
		}
	}
	t.Fatalf("session did not finish; phase %s", s.Phase)
	return nil, nil
}

func finalDE(s *session.Session, level float64) float64 {
	for i := len(s.Readings) - 1; i >= 0; i-- {
		r := s.Readings[i]
		if r.Phase == PhaseSweep && r.Level == level {
			return r.Eval.DE
		}
	}
	return -1
}

func TestQuickSDRReachesTarget(t *testing.T) {
	tv := meter.NewSimTV(false)
	s, _ := walk(t, session.Setup{Format: patterns.SDR, BeforeSweep: true}, tv)
	if s.End == nil {
		t.Fatal("no end snapshot")
	}
	before := -1.0
	for _, r := range s.Readings {
		if r.Phase == PhaseBefore && r.Level == 80 {
			before = r.Eval.DE
		}
	}
	after := finalDE(s, 80)
	if before < 3 {
		t.Fatalf("sim should start out of target, before=%.2f", before)
	}
	if after >= 3 {
		t.Fatalf("80%% gray still %.2f after guidance (stops %v)", after, s.Stops)
	}
	if d := finalDE(s, 20); d >= 3 {
		t.Fatalf("20%% gray still %.2f after guidance (stops %v)", d, s.Stops)
	}
	if len(s.Adjustments) == 0 {
		t.Fatal("no adjustments were suggested")
	}
	if s.Noise <= 0 {
		t.Fatal("noise was not measured")
	}
	if len(s.Sensitivity) == 0 {
		t.Fatal("no sensitivity was learned")
	}
	// SDR targets need measured white, so the sweep has target luminance.
	for _, r := range s.Readings {
		if r.Phase == PhaseSweep && r.Level == 50 && r.Eval.TargetY == 0 {
			t.Fatal("no target luminance for 50% in the sweep")
		}
	}
}

func TestThoroughHDRGoesFurther(t *testing.T) {
	quick, _ := walk(t, session.Setup{Format: patterns.HDR10}, meter.NewSimTV(true))
	thorough, _ := walk(t, session.Setup{Format: patterns.HDR10, Level: session.Thorough}, meter.NewSimTV(true))
	q, th := finalDE(quick, 80), finalDE(thorough, 80)
	if th > q+0.2 {
		t.Fatalf("thorough (%.2f) should not end worse than quick (%.2f)", th, q)
	}
	if len(thorough.Adjustments) < len(quick.Adjustments) {
		t.Fatalf("thorough made fewer changes (%d) than quick (%d)", len(thorough.Adjustments), len(quick.Adjustments))
	}
	if th >= 1.5 {
		t.Fatalf("thorough ended at %.2f", th)
	}
}

func TestAlreadyGoodTVStopsAtOnce(t *testing.T) {
	tv := meter.NewSimTV(false)
	tv.GainErr, tv.OffsetErr = [3]float64{}, [3]float64{}
	s, _ := walk(t, session.Setup{Format: patterns.SDR}, tv)
	if len(s.Adjustments) != 0 {
		t.Fatalf("expected no adjustments, got %d", len(s.Adjustments))
	}
	if s.Stops["gain/1"] != StopPass || s.Stops["offset/1"] != StopPass {
		t.Fatalf("stops %v", s.Stops)
	}
}

func TestSuggestionDirection(t *testing.T) {
	s := session.New(session.Setup{Format: patterns.SDR}, "")
	s.Phase = PhaseGain
	e := session.Eval{DE: 4}
	e.Balance.R, e.Balance.G, e.Balance.B = 98, 100, 105
	sg := suggest(s, PhaseGain, e)
	if sg.Control != "Blue Gain" || sg.Delta != -5 {
		t.Fatalf("got %+v", sg)
	}
	e.Balance.B = 100.3
	e.Balance.R = 100.2
	e.Balance.G = 99.6
	if sg := suggest(s, PhaseGain, e); sg.Delta != 0 {
		t.Fatalf("sub-click error should not suggest a change: %+v", sg)
	}
}
