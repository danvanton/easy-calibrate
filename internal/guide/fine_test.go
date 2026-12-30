package guide

import (
	"testing"

	"github.com/danvanton/easy-calibrate/internal/meter"
	"github.com/danvanton/easy-calibrate/internal/patterns"
	"github.com/danvanton/easy-calibrate/internal/session"
)

func worstGray(s *session.Session) (worst float64) {
	for _, p := range s.Plan()[1:] {
		worst = max(worst, finalDE(s, p.Level))
	}
	return worst
}

func TestFineTuning(t *testing.T) {
	for _, c := range []struct {
		format patterns.Format
		points int
		step   float64
		levels int
	}{{patterns.SDR, 10, 10, 10}, {patterns.HDR10, 10, 10, 10}, {patterns.HDR10, 20, 5, 20}, {patterns.HDR10, 20, 10, 10}, {patterns.HDR10, 10, 5, 10}} {
		tv := meter.NewSimTV(c.format == patterns.HDR10)
		s := session.New(session.Setup{Format: c.format, Step: c.step}, "")
		if walkOn(t, s, tv, 0); s.FineRound != 0 {
			t.Fatal("fine-tuned without being asked to")
		}
		basic := worstGray(s)

		// Start it from the report.
		if err := ChooseFine(s, c.points); err != nil {
			t.Fatal(err)
		}
		if n := len(fineLevels(s)); n != c.levels {
			t.Errorf("%+v: %d levels", c, n)
		}
		steps := walkOn(t, s, tv, 0)
		fine, changes := worstGray(s), 0
		for _, l := range fineLevels(s) {
			changes += len(s.PhaseAdjustments(FinePhase(l), 1))
		}
		t.Logf("%+v: worst gray %.2f -> %.2f in %d changes", c, basic, fine, changes)
		if fine >= basic || fine >= 2 {
			t.Errorf("%+v: worst gray %.2f -> %.2f", c, basic, fine)
		}
		sweeps := 0
		for _, st := range steps {
			if st.Phase == PhaseSweep {
				sweeps++
			}
		}
		if sweeps != len(s.Plan()) || s.End == nil {
			t.Errorf("%+v: swept %d of %d steps again, end %v", c, sweeps, len(s.Plan()), s.End)
		}
	}
}

// Chosen at the question, it runs before the colors; colors aren't redone
// when it's started again later.
func TestFineTuningAndColors(t *testing.T) {
	tv := meter.NewSimTV(true)
	s := session.New(session.Setup{Format: patterns.HDR10, Color: true}, "")
	walkOn(t, s, tv, 10)
	fine, color := s.LastReading(FinePhase(10), 1), s.LastReading(ColorPhase(patterns.ColorWhite), 1)
	if fine == nil || color == nil || fine.ID > color.ID {
		t.Fatalf("fine %+v, color %+v", fine, color)
	}
	colorChanges := len(s.PhaseAdjustments(ColorPhase("Red"), 1))
	if err := ChooseFine(s, 10); err != nil {
		t.Fatal(err)
	}
	walkOn(t, s, tv, 0)
	if s.LastReading(FinePhase(100), 2) == nil {
		t.Error("the second round didn't read")
	}
	if n := len(s.PhaseAdjustments(ColorPhase("Red"), 1)); n != colorChanges {
		t.Error("colors were tuned again")
	}
	for _, c := range patterns.ColorNames {
		if d := colorDE(s, PhaseSweep, c); d >= 3 {
			t.Errorf("%s ended at %.2f", c, d)
		}
	}
}

func TestChooseFineRules(t *testing.T) {
	s := session.New(session.Setup{}, "")
	s.Phase = PhaseGain
	if ChooseFine(s, 10) == nil {
		t.Error("started during Gain")
	}
	s.Phase = PhaseFineAsk
	if ChooseFine(s, 7) == nil {
		t.Error("accepted 7 points")
	}
	if err := ChooseFine(s, 10); err != nil || s.Phase != "fine:100" {
		t.Fatalf("%s %v", s.Phase, err)
	}
	if ChooseFine(s, 10) == nil {
		t.Error("a second tap restarted it")
	}
	if err := Skip(s, "fine:100", false); err != nil || s.Phase != "fine:90" {
		t.Fatalf("%s %v", s.Phase, err)
	}
	if err := Skip(s, "fine:90", true); err != nil || s.Phase != PhaseSweep {
		t.Fatalf("%s %v", s.Phase, err)
	}
	if s.Stops["fine:10/1"] != StopSkipped {
		t.Errorf("stops %v", s.Stops)
	}
}
