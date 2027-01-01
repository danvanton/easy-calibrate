package guide

import (
	"cmp"
	"math"
	"slices"

	"github.com/danvanton/easy-calibrate/internal/session"
)

// Controls don't always work evenly. On an AORUS FV43U, Green gave hardly less
// light from 100 to 95, and then three times as much less per click. Taking
// the first change to hold for the rest sent it from 95 to 86, where 90 was
// right. So the app keeps what was measured at every value a control has had.
// Between those it goes by that, and past them it doesn't trust a single
// change too far.

// unevenness is how much stronger than in its first change a control may turn
// out to be further on.
const unevenness = 3.0

// couldBe is the sensitivity to be prepared for past a first change that
// showed sens: a change must not make things worse even then. The red, green
// and blue controls of a TV work much alike, so if another one has been tried,
// that says it. If not, one that was strong from the start isn't taken to get
// much stronger still, so that only weak ones are held back.
func couldBe(s *session.Session, controls []string, control string, sens float64) float64 {
	other := 0.0
	for _, c := range controls {
		if v, tried := sensitivity(s, c); tried && c != control {
			other = math.Max(other, v)
		}
	}
	if other > 0 {
		return math.Max(sens, other)
	}
	return math.Max(sens, unevenness*math.Min(sens, usual(control)))
}

// point is how much light a control's channel gave at one value (natural log,
// relative to the first value).
type point struct{ at, light float64 }

// curve is the values a control has been measured at, lowest first.
type curve []point

// curveOf collects what the current phase has measured of a control, in all
// its rounds.
func curveOf(s *session.Session, control string) curve {
	controls := phaseControls(s, s.Phase)
	var c curve
	light, at := 0.0, math.NaN()
	for cycle := 1; cycle <= s.Cycle; cycle++ {
		for _, g := range groups(s, s.Phase, cycle) {
			from, moved := g.from[control]
			if !moved {
				continue
			}
			change, ok := map[string]float64(nil), false
			if g.before != nil && g.after != nil {
				change, ok = channelChanges(controls, g)
			}
			if !ok {
				c, at = nil, math.NaN()
				continue
			}
			if from != at { // changed in between, by who knows how much
				c, light = curve{{from, 0}}, 0
			}
			at = g.to[control]
			light += change[control]
			c = slices.DeleteFunc(c, func(p point) bool { return p.at == at })
			c = append(c, point{at, light})
		}
	}
	if at != s.Controls[control] {
		return nil
	}
	slices.SortFunc(c, func(a, b point) int { return cmp.Compare(a.at, b.at) })
	return c
}

// unproven says whether going to a value relies on a single change holding
// beyond where it was measured.
func (c curve) unproven(to float64) bool {
	return len(c) == 2 && (to < c[0].at || to > c[1].at)
}

// factor predicts what moving a control does to its channel's light: what was
// measured as far as that goes, and sens percent per click beyond.
func (c curve) factor(from, to, sens float64) float64 {
	if len(c) < 2 {
		return math.Max(0, 1+(to-from)*sens/100)
	}
	a, outA := c.light(from)
	b, outB := c.light(to)
	return math.Exp(b-a) * math.Max(0, 1+(outB-outA)*sens/100)
}

// light is what was measured at a value, in between two values in proportion.
// Past the ends it is the end's, and how many clicks past is returned too.
func (c curve) light(at float64) (light, past float64) {
	first, last := c[0], c[len(c)-1]
	if at <= first.at {
		return first.light, at - first.at
	}
	if at >= last.at {
		return last.light, at - last.at
	}
	i := slices.IndexFunc(c, func(p point) bool { return p.at > at })
	a, b := c[i-1], c[i]
	return a.light + (b.light-a.light)*(at-a.at)/(b.at-a.at), 0
}
