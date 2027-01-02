package guide

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/danvanton/easy-calibrate/internal/patterns"
	"github.com/danvanton/easy-calibrate/internal/session"
)

// The colors move each other: on a Hisense 55U8H red was set to an error of
// 1.6, and was at 3.3 after the other colors had been adjusted. So after the
// final measurement the app offers, once, to touch up the colors that got
// clearly worse. Each continues from the values it has now, as a second round
// of its phase, and only the colors are measured again afterwards.

// PhaseTouchAsk is where the user chooses whether to do that.
const PhaseTouchAsk = "colors?"

const (
	driftLeast = 2.0 // an error below this is hard to see, so it isn't worth it
	driftRise  = 1.0 // how much worse than when it was set
	touchSlack = 0.3 // as good as when it was set
	touchMost  = 4   // changes to one color
)

// drifted returns the colors that are clearly worse in the final measurement
// than when they were set, with the error they had then.
func drifted(s *session.Session) (colors []string, was map[string]float64) {
	was = map[string]float64{}
	for _, c := range patterns.ColorNames {
		phase := ColorPhase(c)
		r := s.LastColorReading(PhaseSweep, c)
		last := s.LastColorReading(phase, c)
		if r == nil || last == nil || r.ID <= s.SweepFrom || s.Stops[fmt.Sprintf("%s/%d", phase, last.Cycle)] == StopSkipped {
			continue
		}
		set := best(s.PhaseReadings(phase, last.Cycle)).Eval.DE
		if de := r.Eval.DE; de >= math.Max(driftLeast, Goal(s)) && de-set >= driftRise {
			colors = append(colors, c)
			was[c] = set
		}
	}
	return colors, was
}

// offerTouchUp asks about it if there is something to touch up. It returns
// false if there isn't, or if that was asked already.
func offerTouchUp(s *session.Session) bool {
	if s.TouchUp != nil || !s.Setup.Color {
		return false
	}
	colors, was := drifted(s)
	if len(colors) == 0 {
		return false
	}
	s.TouchUp = &session.TouchUp{Colors: colors, Was: was}
	s.Phase = PhaseTouchAsk
	return true
}

func touchAskStep(s *session.Session) (Step, bool) {
	t := s.TouchUp
	if t == nil { // can't be, but don't get stuck
		s.Phase = PhaseDone
		return Step{}, true
	}
	var parts []string
	for _, c := range t.Colors {
		if r := s.LastColorReading(PhaseSweep, c); r != nil {
			parts = append(parts, fmt.Sprintf("%s was at %.1f when you set it, and is at %.1f now.", c, t.Was[c], r.Eval.DE))
		}
	}
	it, title := "it", t.Colors[0]
	if len(t.Colors) > 1 {
		it, title = "them", fmt.Sprintf("%d colors", len(t.Colors))
	}
	return Step{Kind: "choose", Phase: PhaseTouchAsk, Title: "Touch up " + strings.ToLower(title) + "?",
		Message: strings.Join(parts, " ") + fmt.Sprintf(" Adjusting the other colors can do that. You can touch %s up, usually with a change or two, and then the app measures the six colors again. Or keep everything as it is.", it)}, false
}

// ChooseTouchUp answers the question.
func ChooseTouchUp(s *session.Session, run bool) error {
	if s.Phase != PhaseTouchAsk || s.TouchUp == nil {
		return errors.New("the app has already moved on from that step")
	}
	if !run {
		s.Phase = PhaseDone
		return nil
	}
	t := *s.TouchUp
	for _, r := range s.Readings {
		if _, ok := phaseColor(r.Phase); ok {
			t.Cycle = max(t.Cycle, r.Cycle)
		}
	}
	t.Cycle++
	s.TouchUp = &t
	s.Phase, s.Cycle = ColorPhase(t.Colors[0]), t.Cycle
	return nil
}

// touchingUp reports whether the current color phase is such a second round.
func touchingUp(s *session.Session) bool {
	_, ok := phaseColor(s.Phase)
	return ok && s.TouchUp != nil && s.TouchUp.Cycle > 0 && s.Cycle == s.TouchUp.Cycle
}

func nextTouchUp(s *session.Session, color string) {
	t := *s.TouchUp
	if i := slices.Index(t.Colors, color); i >= 0 && i+1 < len(t.Colors) {
		s.Phase = ColorPhase(t.Colors[i+1])
		return
	}
	if !slices.ContainsFunc(s.Adjustments, func(a session.Adjustment) bool {
		_, ok := phaseColor(a.Phase)
		return ok && a.Cycle == t.Cycle
	}) {
		s.Phase = PhaseDone // nothing changed, so the final measurement still holds
		return
	}
	t.From = s.LastID()
	s.TouchUp = &t
	s.Phase = PhaseSweep
}
