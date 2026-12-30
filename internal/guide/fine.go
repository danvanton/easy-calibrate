package guide

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/danvanton/easy-calibrate/internal/session"
	"github.com/danvanton/easy-calibrate/internal/tvs"
)

// Optional fine-tuning of the grays with the TV's 10- or 20-point white
// balance: red, green and blue at each gray level. The user is asked after
// the basic (2-point) grayscale, and can also start it from the report. Each
// level is its own phase, "fine:90", from bright to dark, because the peak
// white is what the other grays are scored against.

// PhaseFineAsk is where the user chooses whether to fine-tune.
const PhaseFineAsk = "fine?"

const finePrefix = "fine:"

// FinePhase is the phase name for one gray level.
func FinePhase(level float64) string { return finePrefix + fmtNum(level) }

func phaseLevel(phase string) (float64, bool) {
	l, ok := strings.CutPrefix(phase, finePrefix)
	if !ok {
		return 0, false
	}
	v, err := strconv.ParseFloat(l, 64)
	return v, err == nil
}

// sensKey is where a control's sensitivity is kept. Multi-point controls
// share one per channel, so each gray step starts from what the last taught.
func sensKey(control string) string {
	if strings.HasSuffix(control, "%") {
		return control[:strings.Index(control, " ")] + " multi-point"
	}
	return control
}

// offerFine moves on from the 2-point grayscale to the fine-tuning question.
func offerFine(s *session.Session) { s.Phase = PhaseFineAsk }

func fineAskStep(s *session.Session) Step {
	msg := "The basic grayscale is done. "
	if whiteBalanceSkipped(s) {
		msg = "The basic grayscale was skipped. "
	}
	if tv := tvs.Find(s.Setup.TV); tv != nil && tv.FinePoints > 0 {
		msg += fmt.Sprintf("Your TV should have a %d-point white balance menu, so you can go further and adjust each gray step on its own. ", tv.FinePoints)
	} else {
		msg += "If your TV has a 10-point or 20-point white balance menu, you can go further and adjust each gray step on its own. "
	}
	return Step{Kind: "choose", Phase: PhaseFineAsk, Title: "Fine-tune the grays?",
		Message: msg + "It takes longer, and you can stop at any step. You can also decide later, from the report."}
}

// ChooseFine starts fine-tuning with a 10- or 20-point control, or with 0
// carries on without it. It is allowed at the question and once finished.
func ChooseFine(s *session.Session, points int) error {
	if s.Phase != PhaseFineAsk && s.Phase != PhaseDone {
		return errors.New("fine-tuning starts after the basic grayscale")
	}
	switch points {
	case 0:
		if s.Phase == PhaseFineAsk {
			toColors(s)
		}
		return nil
	case 10, 20:
	default:
		return fmt.Errorf("fine-tuning needs 10 or 20 points, not %d", points)
	}
	s.FinePoints = points
	s.FineRound++
	s.Cycle = s.FineRound
	s.End = nil
	s.SweepFrom = len(s.Readings) // the final sweep is measured again afterwards
	s.Phase = FinePhase(fineLevels(s)[0])
	return nil
}

// fineLevels are the gray levels to tune, bright to dark: those that the TV
// has a control for and the USB stick has a file for.
func fineLevels(s *session.Session) []float64 {
	spacing := 100 / float64(s.FinePoints)
	var out []float64
	plan := s.Plan()
	for i := len(plan) - 1; i >= 0; i-- {
		l := plan[i].Level
		if n := l / spacing; l > 0 && math.Abs(n-math.Round(n)) < 1e-6 {
			out = append(out, l)
		}
	}
	return out
}

func nextFine(s *session.Session) {
	level, _ := phaseLevel(s.Phase)
	for _, l := range fineLevels(s) {
		if l < level {
			s.Phase = FinePhase(l)
			return
		}
	}
	// Colors that were already done aren't tuned again; the final sweep
	// measures them.
	for k := range s.Stops {
		if strings.HasPrefix(k, colorPrefix) {
			s.Phase = PhaseSweep
			return
		}
	}
	toColors(s)
}

func fineStep(s *session.Session, level float64) (Step, bool) {
	phase, round := s.Phase, s.Cycle
	p := s.Patch(level)
	name := fmtNum(level) + "% gray"
	rs := s.PhaseReadings(phase, round)
	adjs := s.PhaseAdjustments(phase, round)
	step := Step{Phase: phase, Cycle: round, Patch: &p, Title: "Fine-tune " + name, Controls: session.FineControls(level)}
	levels := fineLevels(s)
	for i, l := range levels {
		if l == level {
			step.Progress = fmt.Sprintf("step %d of %d", i+1, len(levels))
		}
	}

	if s.Stops[stopKey(s)] != "" {
		if sug, ok := restore(s, name, step.Controls, rs); ok {
			step.Kind, step.Suggestion = "adjust", &sug
			step.Title = "Set the best values for " + name
			step.Message = "The last changes didn't help, so go back to the values that measured best."
			return step, false
		}
		nextFine(s)
		return Step{}, true
	}

	if len(rs) == 0 || (len(adjs) > 0 && adjs[len(adjs)-1].ReadingAfter == 0) {
		step.Kind = "read"
		step.Message = fmt.Sprintf("Play “%s”, then press Read.", p.File)
		if len(rs) > 0 {
			step.Message = "Keep the same pattern playing and press Read to check your change."
		}
		return step, false
	}

	learn(s, phase, round)
	last := rs[len(rs)-1]
	sug := suggest(s, phase, last.Eval)
	gain := last.Eval.DE
	if sug.Delta == 0 {
		gain = 0
	}
	// Choosing to fine-tune means going past "good enough", so the goal is
	// the Thorough one at any level setting.
	goal := math.Min(ThoroughGoal, s.Setup.PassDE)
	if reason := tuneStop(s, rs, len(adjs), gain, goal); reason != "" {
		s.Stops[stopKey(s)] = reason
		return Step{}, true
	}
	ev := last.Eval
	step.Kind, step.Suggestion, step.Eval, step.Pass = "adjust", &sug, &ev, ev.DE < s.Setup.PassDE
	step.Message = fmt.Sprintf("Open the TV's %d-point white balance menu, pick the %s%% step, make this change, then enter the new value. "+
		"If the TV's value doesn't start where the app says, move it by the same number of clicks. Error %.1f (fine-tuning aims for %.1f).",
		s.FinePoints, fmtNum(level), ev.DE, goal)
	return step, false
}
