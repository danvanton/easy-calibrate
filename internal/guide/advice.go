package guide

import (
	"fmt"
	"math"
	"strings"

	"github.com/danvanton/easy-calibrate/internal/colorsci"
	"github.com/danvanton/easy-calibrate/internal/session"
)

// Advice for the red, green and blue controls: 2-point Gain and Offset, and
// the multi-point ones of fine-tuning.
//
// Each control is taken to scale the light of its own channel by some percent
// per click. The app learns that percentage from every change, predicts the
// error after each possible change, and suggests the best. It also learns
// where a control stops working: a channel that is already at its maximum
// can't be raised, and then the others have to come down instead.

const (
	minResponse  = 0.05 // percent per click; less is no effect
	minShare     = 0.2  // share of a control's usual effect below which it did nothing
	minShareNew  = 0.1  // the same while the usual effect is only assumed
	minLearn     = 0.5  // percent; a smaller change may be noise, so it doesn't say what a click does
	maxFirst     = 10   // most clicks for the first change of a multi-point control
	clearChange  = 1.0  // percent; a change this big can't be meter noise
	minBalance   = 1.0  // percent; a channel this empty can't be compared
	minColorNits = 0.4  // below it the Spyder5 was seen to miss blue
)

// Sensitivity is the learned percent change of a channel's light per click.
func Sensitivity(s *session.Session, control string) float64 {
	v, _ := sensitivity(s, control)
	return v
}

// sensitivity also says whether it was measured on this TV or is assumed.
func sensitivity(s *session.Session, control string) (float64, bool) {
	if v, ok := s.Sensitivity[session.SensName(control)]; ok && v > 0 {
		return v, true
	}
	return usual(control), false
}

// usual is the sensitivity assumed for a control until it has been tried.
func usual(control string) float64 {
	if strings.HasSuffix(control, "Offset") {
		return DefaultOffSens
	}
	return DefaultGainSens
}

// advise returns the changes to make next, or the reason to stop. With a
// reason, changes are the controls to put back before that.
func advise(s *session.Session, controls []string, rs []session.Reading, changes int, goal float64) ([]Suggestion, string) {
	e := rs[len(rs)-1].Eval
	back := pastLimits(s, controls)
	sug, gain := suggest(s, controls, e)
	reason := tuneStop(s, rs, changes, gain, goal)
	if reason != "" {
		return back, reason
	}
	for _, b := range back {
		if b.Control == sug.Control {
			return back, ""
		}
	}
	return append(back, sug), ""
}

// pastLimits suggests putting back the controls that were moved to where they
// have no effect.
func pastLimits(s *session.Session, controls []string) (out []Suggestion) {
	for _, c := range controls {
		l, from := s.Limits[c], s.Controls[c]
		to := from
		if l.Up != nil && from > *l.Up {
			to = *l.Up
		} else if l.Down != nil && from < *l.Down {
			to = *l.Down
		}
		if to != from {
			out = append(out, newSuggestion(c, from, to, fmt.Sprintf("Moving %s from %s to %s did nothing, so put it back.", c, fmtNum(to), fmtNum(from))))
		}
	}
	return out
}

// suggest predicts the error after every change of one control and picks the
// best. It also returns the predicted drop in error; Delta is 0 if no change
// helps, for example when even one click would overshoot.
func suggest(s *session.Session, controls []string, e session.Eval) (Suggestion, float64) {
	y := e.Y
	if y <= 0 {
		y = 100
	}
	ref := math.Max(measuredY(s, 100), y)
	rgb := [3]float64{e.Balance.R, e.Balance.G, e.Balance.B}
	score := func(rgb [3]float64) float64 {
		for i := range rgb {
			rgb[i] *= y / 100
		}
		return colorsci.GrayDeltaE2000Ref(colorsci.RGBToXYZ(rgb, Gamut(s)), ref)
	}
	now := score(rgb)
	bestDE, ch, delta := now, -1, 0.0
	for i, c := range controls {
		sens, tried := sensitivity(s, c)
		limit := limitOf(s, c)
		seen := curveOf(s, c)
		most := probeClicks
		if tried {
			most = maxClicks
			if len(seen) == 0 && strings.HasSuffix(c, "%") {
				most = maxFirst // what was learned at another gray may not hold here
			}
		}
		for n := 1; n <= most; n++ {
			for _, d := range []float64{float64(n), float64(-n)} {
				to := s.Controls[c] + d
				if (d > 0 && limit.Up != nil && to > *limit.Up) || (d < 0 && limit.Down != nil && to < *limit.Down) {
					continue
				}
				next := rgb
				next[i] *= seen.factor(s.Controls[c], to, sens)
				if de := score(next); de < bestDE-1e-9 {
					if n > 1 && seen.unproven(to) {
						next[i] = rgb[i] * seen.factor(s.Controls[c], to, couldBe(s, controls, c, sens))
						if score(next) > now {
							continue
						}
					}
					bestDE, ch, delta = de, i, d
				}
			}
		}
	}
	if ch < 0 {
		return Suggestion{}, 0
	}
	from := s.Controls[controls[ch]]
	return newSuggestion(controls[ch], from, from+delta, describeTint(s, controls, e.Balance)), now - bestDE
}

// describeTint says in plain words what is off, and why the obvious control
// isn't the one to use when it has run out.
func describeTint(s *session.Session, controls []string, b colorsci.Balance) string {
	where := "Whites"
	if strings.HasSuffix(controls[0], "Offset") {
		where = "Dark grays"
	} else if level, ok := phaseLevel(s.Phase); ok {
		where = fmtNum(level) + "% grays"
	}
	v := [3]float64{b.R, b.G, b.B}
	hi, lo := 0, 0
	for i := range v {
		if v[i] > v[hi] {
			hi = i
		}
		if v[i] < v[lo] {
			lo = i
		}
	}
	tint := [3]string{"reddish", "greenish", "bluish"}[hi]
	if math.Abs(v[lo]-100) > math.Abs(v[hi]-100) {
		tint = [3]string{"short of red (cyan tint)", "short of green (magenta tint)", "short of blue (yellow tint)"}[lo]
	}
	msg := fmt.Sprintf("%s are %s: red %.1f%%, green %.1f%%, blue %.1f%%.", where, tint, b.R, b.G, b.B)
	if l := limitOf(s, controls[lo]); l.Up != nil && s.Controls[controls[lo]] >= *l.Up {
		msg += fmt.Sprintf(" %s has nothing more to give, so the other colors come down to match it.", controls[lo])
	}
	return msg
}

// group is the changes made between the same two readings, as the net move of
// each control.
type group struct {
	from, to      map[string]float64
	before, after *session.Reading
	ids           []int // of the adjustments
}

// newGroups returns the phase's changes that were read but not learned from
// yet, and marks them as learned.
func newGroups(s *session.Session, phase string, cycle int) (out []group) {
	if s.Learned == nil {
		s.Learned = map[int]bool{}
	}
	for _, g := range groups(s, phase, cycle) {
		if s.Learned[g.ids[len(g.ids)-1]] {
			continue
		}
		for _, id := range g.ids {
			s.Learned[id] = true
		}
		if len(g.from) > 0 && g.before != nil && g.after != nil {
			out = append(out, g)
		}
	}
	return out
}

// groups returns the phase's changes that were read.
func groups(s *session.Session, phase string, cycle int) (out []group) {
	adjs := s.PhaseAdjustments(phase, cycle)
	for i := 0; i < len(adjs); {
		j := i
		g := group{from: map[string]float64{}, to: map[string]float64{}}
		for ; j < len(adjs) && adjs[j].ReadingAfter == adjs[i].ReadingAfter; j++ {
			a := adjs[j]
			if _, ok := g.from[a.Control]; !ok {
				g.from[a.Control] = a.Before
			}
			g.to[a.Control] = a.After
			g.ids = append(g.ids, a.ID)
		}
		first, last := adjs[i], adjs[j-1]
		i = j
		if first.ReadingAfter == 0 {
			continue
		}
		for c, v := range g.from {
			if g.to[c] == v {
				delete(g.from, c)
				delete(g.to, c)
			}
		}
		g.before, g.after = s.Reading(first.ReadingBefore), s.Reading(last.ReadingAfter)
		out = append(out, g)
	}
	return out
}

// channelChanges is how much more light the channel of each control moved in g
// gives than before (natural log). It is compared with the channels that
// weren't touched, so that the TV getting dimmer as it warms up isn't taken for
// an effect. That needs at least one untouched channel; without one, or if some
// other setting that may have moved the colors was changed too, ok is false.
func channelChanges(controls []string, g group) (out map[string]float64, ok bool) {
	var ratio [3]float64
	b, a := g.before.Eval.Balance, g.after.Eval.Balance
	for i, v := range [3][2]float64{{b.R, a.R}, {b.G, a.G}, {b.B, a.B}} {
		if v[0] < minBalance || v[1] < minBalance {
			return nil, false
		}
		ratio[i] = math.Log(v[1] / v[0])
	}
	still, n, ours := 0.0, 0, 0
	for i, c := range controls {
		if _, moved := g.from[c]; moved {
			ours++
		} else {
			still += ratio[i]
			n++
		}
	}
	if n == 0 || ours < len(g.from) {
		return nil, false
	}
	out = map[string]float64{}
	for i, c := range controls {
		if _, moved := g.from[c]; moved {
			out[c] = ratio[i] - still/float64(n)
		}
	}
	return out, true
}

// learn updates the sensitivities and limits from this phase's new changes.
func learn(s *session.Session, phase string, cycle int) {
	controls := phaseControls(s, phase)
	for _, g := range newGroups(s, phase, cycle) {
		changes, ok := channelChanges(controls, g)
		if !ok {
			continue
		}
		for _, c := range controls {
			if v, moved := changes[c]; moved {
				learnMove(s, c, g.from[c], g.to[c], 100*(math.Exp(v)-1))
			}
		}
	}
}

// phaseControls are the red, green and blue controls a phase adjusts.
func phaseControls(s *session.Session, phase string) []string {
	if level, ok := phaseLevel(phase); ok {
		control, _ := fineControl(s, level)
		return session.FineControls(control)
	}
	if phase == PhaseOffset {
		return session.WhiteBalanceControls[3:]
	}
	return s.Setup.GainControls()
}

// learnMove learns from one control's move and the percent change it made.
func learnMove(s *session.Session, control string, from, to, change float64) {
	clicks := math.Abs(to - from)
	up := to > from
	if !up {
		change = -change
	}
	perClick := change / clicks
	old, tried := sensitivity(s, control)
	limit := s.Limits[control]
	set := func(l session.Limit) {
		if s.Limits == nil {
			s.Limits = map[string]session.Limit{}
		}
		s.Limits[control] = l
	}

	share := minShareNew
	if tried {
		share = minShare
	}
	least := math.Max(minResponse, share*old)
	// The grays of fine-tuning drift by up to half a percent between readings,
	// so a few clicks that do no more than that did nothing.
	if perClick < least || strings.HasSuffix(control, "%") && clicks >= 3 && change < clearChange {
		// Coming back from beyond a limit is expected to do nothing. And one
		// weak click says little: it may be meter noise.
		if (!up && limit.Up != nil && from > *limit.Up) || (up && limit.Down != nil && from < *limit.Down) || clicks*old < 1 {
			return
		}
		if up {
			limit.Up = &from
		} else {
			limit.Down = &from
		}
		set(limit)
		return
	}

	// It works here after all, so any limit is further out.
	clear := change >= clearChange
	if far := math.Max(from, to); clear && limit.Up != nil && far > *limit.Up {
		limit.Up = nil
		if !up {
			limit.Up = &far // coming down from there worked; going up to it didn't
		}
		set(limit)
	}
	if far := math.Min(from, to); clear && limit.Down != nil && far < *limit.Down {
		limit.Down = nil
		if up {
			limit.Down = &far
		}
		set(limit)
	}
	if perClick >= 20 || change < minLearn {
		return
	}
	if tried {
		// Later moves count for more the more clicks they were.
		perClick = old + clicks/(clicks+1)*(perClick-old)
	}
	s.Sensitivity[session.SensName(control)] = perClick
}
