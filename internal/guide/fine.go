package guide

import (
	"errors"
	"fmt"
	"math"
	"slices"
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

const samePeak = 0.97 // share of peak white from which a gray counts as being at it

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

// offerFine moves on from the 2-point grayscale to the fine-tuning question.
// Monitors have no controls for it.
func offerFine(s *session.Session) {
	if s.Setup.Monitor {
		toColors(s)
		return
	}
	s.Phase = PhaseFineAsk
}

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
	if s.Setup.Monitor {
		return errors.New("monitors have no 10- or 20-point white balance")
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
	s.TouchUp = nil          // it may be worth another one then
	s.SweepFrom = s.LastID() // the final sweep is measured again afterwards
	offerFinder(s)
	return nil
}

// fineLevels are the gray levels to tune, bright to dark: those that the TV
// has a control for and the USB stick has a file for. Each control is used for
// one gray, the one it changes most.
func fineLevels(s *session.Session) []float64 {
	var out []float64
	used := map[float64]bool{}
	plan := s.Plan()
	for i := len(plan) - 1; i >= 0; i-- {
		if c, ok := fineControl(s, plan[i].Level); ok && !used[c] {
			used[c] = true
			out = append(out, plan[i].Level)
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

// noUse says why more changes of a step would be a waste of time: its controls
// do nothing, or the TV is already at its peak and they did nothing there. On
// the first Hisense, 100%, 90% and 30% took 14 readings without any effect.
func noUse(s *session.Session, controls []string, adjs []session.Adjustment, ev session.Eval) string {
	if peak := measuredY(s, 100); ev.Y >= samePeak*peak {
		for l := range s.Stops {
			phase, round, _ := strings.Cut(l, "/")
			if level, ok := phaseLevel(phase); ok && level > 0 && l != stopKey(s) && round == fmt.Sprint(s.Cycle) &&
				(s.Stops[l] == StopDead || s.Stops[l] == StopPeak) && lastY(s, phase) >= samePeak*peak {
				return StopPeak
			}
		}
	}
	// One control may have run out: a color at its maximum can't be raised.
	// But lowering one always works if the controls of this step do.
	tried, down := 0, false
	for _, c := range controls {
		i := slices.IndexFunc(adjs, func(a session.Adjustment) bool { return a.Control == c })
		if i < 0 {
			continue
		}
		from, l := adjs[i].Before, s.Limits[c]
		noDown := l.Down != nil && *l.Down >= from
		if noDown || l.Up != nil && *l.Up <= from {
			tried++
		}
		down = down || noDown
	}
	if tried >= 2 && down {
		return StopDead
	}
	return ""
}

// lastY is the luminance of the newest reading of a phase.
func lastY(s *session.Session, phase string) float64 {
	for i := len(s.Readings) - 1; i >= 0; i-- {
		if s.Readings[i].Phase == phase {
			return s.Readings[i].XYZ.Y
		}
	}
	return 0
}

// settle is what to set a finished step to: the values that measured best, but
// never a control past where it does nothing. Such a reading was only better
// by chance.
func settle(s *session.Session, name string, controls []string, rs []session.Reading) []Suggestion {
	if s.Stops[stopKey(s)] == StopSkipped {
		return nil
	}
	back := pastLimits(s, controls)
	for _, c := range restore(s, name, controls, rs) {
		l := s.Limits[c.Control]
		past := l.Up != nil && c.To > *l.Up || l.Down != nil && c.To < *l.Down
		if !past && !slices.ContainsFunc(back, func(b Suggestion) bool { return b.Control == c.Control }) {
			back = append(back, c)
		}
	}
	return back
}

func fineStep(s *session.Session, level float64) (Step, bool) {
	phase, round := s.Phase, s.Cycle
	p := s.Patch(level)
	name := fmtNum(level) + "% gray"
	rs := s.PhaseReadings(phase, round)
	adjs := s.PhaseAdjustments(phase, round)
	control, _ := fineControl(s, level)
	step := Step{Phase: phase, Cycle: round, Patch: &p, Title: "Fine-tune " + name, Controls: session.FineControls(control)}
	levels := fineLevels(s)
	for i, l := range levels {
		if l == level {
			step.Progress = fmt.Sprintf("step %d of %d", i+1, len(levels))
		}
	}

	if s.Stops[stopKey(s)] != "" {
		if step.Changes = settle(s, name, step.Controls, rs); len(step.Changes) > 0 {
			step.Kind = "adjust"
			step.Title = "Set the best values for " + name
			step.Message = "The last changes didn't help, so go back. The app doesn't need to read this gray again."
			return step, false
		}
		nextFine(s)
		return Step{}, true
	}

	if len(rs) == 0 || (len(adjs) > 0 && adjs[len(adjs)-1].ReadingAfter == 0) {
		step.Kind = "read"
		step.Message = readFile
		if len(rs) > 0 {
			step.Message = "Keep the same pattern playing and press Read to check your change."
		}
		return step, false
	}

	learn(s, phase, round)
	ev := rs[len(rs)-1].Eval
	if ev.Y < minColorNits {
		s.Stops[stopKey(s)] = StopDark
		return Step{}, true
	}
	if reason := noUse(s, step.Controls, adjs, ev); reason != "" {
		s.Stops[stopKey(s)] = reason
		return Step{}, true
	}
	// Choosing to fine-tune means going past "good enough", so the goal is
	// the Thorough one at any level setting.
	goal := math.Min(ThoroughGoal, s.Setup.PassDE)
	changes, reason := advise(s, step.Controls, rs, len(adjs), goal)
	if reason != "" {
		s.Stops[stopKey(s)] = reason
		return Step{}, true
	}
	step.Kind, step.Changes, step.Eval, step.Pass = "adjust", changes, &ev, ev.DE < s.Setup.PassDE
	step.Find = fmt.Sprintf("Open the TV's %d-point white balance menu, and pick the %s%% step.", s.FinePoints, fmtNum(control))
	step.Message = fmt.Sprintf("Error %.1f. Fine-tuning aims for %.1f. If the TV didn't start where the app says, move it by the same number of clicks.", ev.DE, goal)
	if control != level {
		step.Message += fmt.Sprintf(" On this TV, the %s%% controls are the ones that change %s.", fmtNum(control), name)
	}
	return step, false
}
