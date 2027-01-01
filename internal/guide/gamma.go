package guide

import (
	"fmt"
	"math"

	"github.com/danvanton/easy-calibrate/internal/patterns"
	"github.com/danvanton/easy-calibrate/internal/session"
)

// Gamma, for SDR only. It decides how light every gray between black and white
// is, while Brightness mostly moves the darkest ones. So it is judged on the
// middle gray and set before Brightness: otherwise Brightness is asked to make
// up for a wrong Gamma, which takes many clicks and hides detail in the dark.
//
// A TV's Gamma setting is a list of names, and the names don't always say what
// the TV does, so the app has the user try one and measures it.

// PhaseGamma comes between Contrast and Brightness.
const PhaseGamma = "gamma"

const (
	gammaLevel      = 50.0 // percent, the patch Gamma is judged on
	gammaDarkLevel  = 30.0 // percent, tells a wrong Gamma from a wrong Brightness
	gammaPass       = 0.15 // share of the target luminance that is close enough
	gammaDarkRatio  = 3.0  // Gamma moves 30 % gray 1.7 times as much as 50 % (as logs); Brightness far more
	maxGammaChanges = 6
)

// gammaTry is what the middle gray measured with one Gamma choice.
type gammaTry struct {
	choice string // "" if it isn't known
	off    float64
	y      float64
}

func gammaStep(s *session.Session) (Step, bool) {
	stop := s.Stops[stopKey(s)]
	if s.Setup.Format == patterns.HDR10 || stop == StopSkipped {
		nextLevels(s)
		return Step{}, true
	}
	step := Step{Phase: s.Phase, Cycle: s.Cycle, Title: "Check Gamma", Controls: []string{session.Gamma}}
	adjs := s.PhaseAdjustments(s.Phase, s.Cycle)
	pending := len(adjs) > 0 && adjs[len(adjs)-1].ReadingAfter == 0
	if stop != "" && pending {
		nextLevels(s) // the best choice was just set again
		return Step{}, true
	}
	read := func(level float64, message string) (Step, bool) {
		p := s.Patch(level)
		step.Kind, step.Patch = "read", &p
		step.Message = fmt.Sprintf(message, p.File)
		return step, false
	}

	// White has to be read again if Contrast was changed after its last reading.
	contrast := s.PhaseAdjustments(PhaseContrast, s.Cycle)
	if n := len(contrast); n > 0 && contrast[n-1].ReadingAfter == 0 && newestGray(s, 100, 0, PhaseGamma) == nil {
		return read(100, "Contrast was changed, so white is needed again. Play “%s”, then press Read.")
	}

	if s.Stops[prepKey(prepGamma)] != "" {
		s.Stops[stopKey(s)] = StopPrep // no need to ask twice
		nextLevels(s)
		return Step{}, true
	}

	// The first measurements count if nothing was changed since.
	phases := []string{PhaseGamma}
	if len(contrast) == 0 && len(adjs) == 0 {
		phases = append(phases, PhaseBefore)
	}
	since := 0
	if len(adjs) > 0 {
		since = adjs[len(adjs)-1].ReadingAfter
	}
	mid := newestGray(s, gammaLevel, since, phases...)
	if pending {
		return read(gammaLevel, "Play “%s” and press Read to check your change.")
	}
	if mid == nil {
		return read(gammaLevel, "The TV's Gamma setting decides how light the middle grays are. Play “%s”, then press Read.")
	}
	p := s.Patch(gammaLevel)
	target := TargetY(s, p)
	if target <= 0 {
		s.Stops[stopKey(s)] = StopSkipped
		return Step{}, true
	}

	tries := gammaTries(s, len(contrast) == 0, target)
	now, best := tries[len(tries)-1], tries[0]
	for _, t := range tries {
		if math.Abs(t.off) < math.Abs(best.off) {
			best = t
		}
	}
	if stop != "" {
		if best.choice == now.choice {
			nextLevels(s)
			return Step{}, true
		}
		text := fmt.Sprintf("Set Gamma back to %s.", best.choice)
		if best.choice == "" {
			text = "Set Gamma back to what it was before you changed it."
		}
		step.Kind, step.Title = "pick", "Set the best Gamma"
		step.Message = "None of the choices matched, so use the one that measured closest."
		step.Changes = []Suggestion{{Control: session.Gamma, Choice: best.choice, Text: text,
			Why: fmt.Sprintf("%s measured %s nits with it, and the target is %s.", p.Name, nits(best.y), nits(target))}}
		return step, false
	}

	if math.Abs(mid.XYZ.Y/target-1) <= gammaPass {
		s.Stops[stopKey(s)] = StopPass
		return Step{}, true
	}
	if len(adjs) == 0 {
		dark := newestGray(s, gammaDarkLevel, 0, phases...)
		if dark == nil {
			return read(gammaDarkLevel, "The middle gray is off. One darker gray shows whether Gamma is the cause. Play “%s”, then press Read.")
		}
		if ratio := (logNits(dark.XYZ.Y) - math.Log(TargetY(s, s.Patch(gammaDarkLevel)))) / now.off; ratio <= 0 || ratio >= gammaDarkRatio {
			s.Stops[stopKey(s)] = StopNotGamma
			return Step{}, true
		}
	}
	if len(adjs) >= maxGammaChanges {
		s.Stops[stopKey(s)] = StopReach
		return Step{}, true
	}

	how, want, number := "lighter", "darker", "higher"
	if now.off < 0 {
		how, want, number = "darker", "lighter", "lower"
	}
	step.Kind, step.Title, step.Patch = "pick", "Change Gamma", &p
	step.Message = "Change the TV's Gamma setting, then enter the name of the choice you picked. Go by the readings, since the names don't always match what a TV does."
	if now.choice == "" && len(adjs) == 0 {
		step.Message += " Note what it says now first, in case you need to go back."
	}
	why := fmt.Sprintf("%s measures %s nits and should be about %s, so the middle grays are %s than they should be. Brightness can't fix that without spoiling the dark parts.",
		p.Name, nits(now.y), nits(target), how)
	if len(adjs) > 0 {
		why += " Tried so far:"
		for i, t := range tries {
			name := t.choice
			if name == "" {
				name = "the first choice"
			}
			sep := ","
			if i == 0 {
				sep = ""
			}
			why += fmt.Sprintf("%s %s (%+.0f%%)", sep, name, (t.y/target-1)*100)
		}
		why += "."
	}
	step.Changes = []Suggestion{{Control: session.Gamma, Why: why,
		Text: fmt.Sprintf("Pick a Gamma choice that makes the picture %s. That is usually a %s number.", want, number)}}
	return step, false
}

// newestGray is the newest gray reading of a level from some phases, with at
// least the given ID, or nil.
func newestGray(s *session.Session, level float64, since int, phases ...string) *session.Reading {
	for i := len(s.Readings) - 1; i >= 0; i-- {
		r := &s.Readings[i]
		if r.Color != "" || r.Level != level || r.ID < since {
			continue
		}
		for _, p := range phases {
			if r.Phase == p {
				return r
			}
		}
	}
	return nil
}

// gammaTries lists the middle gray readings, oldest first, with the Gamma
// choice each was taken with. The last one is how the TV is now.
func gammaTries(s *session.Session, useBefore bool, target float64) (out []gammaTry) {
	adjs := s.PhaseAdjustments(PhaseGamma, s.Cycle)
	add := func(r session.Reading) {
		choice := s.Choice(session.Gamma)
		for _, a := range adjs {
			if a.Control == session.Gamma && (a.ReadingAfter == 0 || a.ReadingAfter > r.ID) {
				choice = a.ChoiceBefore
				break
			}
		}
		out = append(out, gammaTry{choice, logNits(r.XYZ.Y) - math.Log(target), r.XYZ.Y})
	}
	if r := newestGray(s, gammaLevel, 0, PhaseBefore); useBefore && r != nil {
		add(*r)
	}
	for _, r := range s.PhaseReadings(PhaseGamma, s.Cycle) {
		if r.Color == "" && r.Level == gammaLevel {
			add(r)
		}
	}
	return out
}
