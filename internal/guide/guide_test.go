package guide

import (
	"context"
	"slices"
	"testing"

	"github.com/danvanton/easy-calibrate/internal/colorsci"

	"github.com/danvanton/easy-calibrate/internal/meter"
	"github.com/danvanton/easy-calibrate/internal/patterns"
	"github.com/danvanton/easy-calibrate/internal/session"
)

// walk drives a whole session against the simulated TV, doing exactly what
// the guidance says, and returns the session.
func walk(t *testing.T, setup session.Setup, tv *meter.SimTV) (*session.Session, []Step) {
	t.Helper()
	s := session.New(setup, "")
	return s, walkOn(t, s, tv, 0)
}

// walkOn carries on with a session until it's done. fine is the answer to the
// fine-tuning question.
func walkOn(t *testing.T, s *session.Session, tv *meter.SimTV, fine int) []Step {
	t.Helper()
	m := &meter.SimMeter{TV: tv}
	var steps []Step
	for i := 0; i < 400; i++ {
		st := Next(s)
		steps = append(steps, st)
		switch st.Kind {
		case "done":
			return steps
		case "video":
			playInto(t, s, tv, st)
		case "choose":
			if st.Phase == PhaseFindAsk {
				if err := ChooseFinder(s, true); err != nil {
					t.Fatal(err)
				}
				continue
			}
			if err := ChooseFine(s, fine); err != nil {
				t.Fatal(err)
			}
		case "read":
			tv.ShowColor(st.Patch.Signal, st.Patch.Color, st.Patch.Rel)
			r, err := m.Read(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			s.AddReading(session.Reading{Phase: st.Phase, Cycle: st.Cycle, Level: st.Patch.Level, Color: st.Patch.Color, XYZ: r.XYZ, Raw: r.Raw, Time: r.Time,
				Eval: Evaluate(s, *st.Patch, r.XYZ)})
		case "adjust":
			apply(t, s, tv, st)
		case "pick":
			c := st.Changes[0].Choice
			for _, x := range []string{"2.2", "2.4", "2.6"} { // the next in the menu
				if c == "" && (s.Choice(session.Gamma) == "BT.1886" && len(s.PhaseAdjustments(PhaseGamma, 1)) == 0 || x > s.Choice(session.Gamma)) {
					c = x
				}
			}
			if c == "" { // the end of the menu
				if err := Skip(s, st.Phase, false); err != nil {
					t.Fatal(err)
				}
				continue
			}
			if _, err := s.AddChoice(session.Gamma, c, true); err != nil {
				t.Fatal(err)
			}
			tv.Choose(session.Gamma, c)
		case "enter":
			v := map[string]float64{session.Brightness: tv.Bright, session.Contrast: tv.Contrast}[st.Controls[0]]
			if err := s.Correct(st.Controls[0], v); err != nil {
				t.Fatal(err)
			}
		default:
			t.Fatalf("unexpected step %+v", st)
		}
	}
	t.Fatalf("session did not finish; phase %s", s.Phase)
	return nil
}

// apply makes every change a step asks for.
func apply(t *testing.T, s *session.Session, tv *meter.SimTV, st Step) {
	t.Helper()
	if len(st.Changes) == 0 || st.Suggestion == nil {
		t.Fatalf("nothing to change in %+v", st)
	}
	for _, sg := range st.Changes {
		if sg.Delta == 0 || !slices.Contains(st.Controls, sg.Control) {
			t.Fatalf("bad change %+v in %+v", sg, st)
		}
		if _, err := s.AddAdjustment(sg.Control, sg.To, true); err != nil {
			t.Fatal(err)
		}
		if tv != nil {
			tv.Adjust(sg.Control, sg.Delta)
		}
	}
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
	gains := session.WhiteBalanceControls[:3]
	sg, _ := suggest(s, gains, e)
	if sg.Control != "Blue Gain" || sg.Delta != -4 {
		t.Fatalf("got %+v", sg)
	}
	e.Balance.B = 100.1
	e.Balance.R = 100.1
	e.Balance.G = 99.9
	if sg, gain := suggest(s, gains, e); gain >= minColorGain {
		t.Fatalf("sub-click error should not suggest a change: %+v", sg)
	}
}

func TestWhiteReadFirstWithoutBeforeSweep(t *testing.T) {
	s := session.New(session.Setup{Format: patterns.SDR}, "")
	st := Next(s)
	if st.Phase != PhaseWhite || st.Kind != "read" || st.Patch.Level != 100 {
		t.Fatalf("first step = %+v, want a 100%% white reading", st)
	}
}

// Gains changed together are told apart by channel, with the untouched one as
// the reference. A change to some other setting spoils that.
func TestLearnFromSeveralChanges(t *testing.T) {
	s := session.New(session.Setup{Format: patterns.SDR}, "")
	s.Phase, s.Cycle = PhaseGain, 1
	s.AddReading(session.Reading{Level: 80, Eval: session.Eval{Balance: colorsciBalance(100, 100, 108)}})
	s.AddAdjustment("Blue Gain", -4, true)
	s.AddAdjustment("Red Gain", 2, false)
	s.AddReading(session.Reading{Level: 80, Eval: session.Eval{Balance: colorsciBalance(101, 100, 100)}})
	learn(s, PhaseGain, 1)
	if b, r := s.Sensitivity["Blue Gain"], s.Sensitivity["Red Gain"]; b < 1.8 || b > 1.9 || r < 0.49 || r > 0.51 {
		t.Fatalf("learned %v, want Blue 1.85 and Red 0.5", s.Sensitivity)
	}
	s3 := session.New(session.Setup{Format: patterns.SDR}, "")
	s3.Phase, s3.Cycle = PhaseGain, 1
	s3.AddReading(session.Reading{Level: 80, Eval: session.Eval{Balance: colorsciBalance(100, 100, 108)}})
	s3.AddAdjustment("Blue Gain", -4, true)
	s3.AddAdjustment("Color Temperature", 1, false)
	s3.AddReading(session.Reading{Level: 80, Eval: session.Eval{Balance: colorsciBalance(101, 100, 100)}})
	learn(s3, PhaseGain, 1)
	if len(s3.Sensitivity) != 0 {
		t.Fatalf("learned %v although another setting changed too", s3.Sensitivity)
	}
	// The same control entered twice (a corrected typo) is one change.
	s2 := session.New(session.Setup{Format: patterns.SDR}, "")
	s2.Phase, s2.Cycle = PhaseGain, 1
	s2.AddReading(session.Reading{Level: 80, Eval: session.Eval{Balance: colorsciBalance(100, 100, 108)}})
	s2.AddAdjustment("Blue Gain", -40, true)
	s2.AddAdjustment("Blue Gain", -4, true)
	s2.AddReading(session.Reading{Level: 80, Eval: session.Eval{Balance: colorsciBalance(100, 100, 100)}})
	learn(s2, PhaseGain, 1)
	if got := s2.Sensitivity["Blue Gain"]; got < 1.8 || got > 1.9 { // 7.4 % down in 4 clicks
		t.Fatalf("Blue Gain sensitivity %v, want 1.85", got)
	}
}

func TestBestSetAfterTradeoff(t *testing.T) {
	s := session.New(session.Setup{Format: patterns.SDR}, "")
	s.Phase, s.Cycle = PhaseBest, MaxCycles
	s.Cycles = []session.CycleSummary{
		{Cycle: 1, GainDE: 1, OffsetDE: 1, Controls: map[string]float64{"Blue Gain": -3, "Green Offset": -2}},
		{Cycle: 2, GainDE: 3, OffsetDE: 2, Controls: map[string]float64{"Blue Gain": -5, "Green Offset": 1}},
	}
	s.Controls["Blue Gain"], s.Controls["Green Offset"] = -5, 1
	for i := 0; i < 3; i++ {
		st := Next(s)
		if st.Kind != "adjust" {
			break
		}
		apply(t, s, nil, st)
	}
	if s.Controls["Blue Gain"] != -3 || s.Controls["Green Offset"] != -2 {
		t.Fatalf("controls %v, want round 1's", s.Controls)
	}
	if st := Next(s); st.Phase != PhaseFineAsk {
		t.Fatalf("after the best set: %+v, want the fine-tuning question", st)
	}
}

func colorsciBalance(r, g, b float64) colorsci.Balance { return colorsci.Balance{R: r, G: g, B: b} }
