package guide

import (
	"fmt"
	"math"
	"slices"

	"github.com/danvanton/easy-calibrate/internal/colorsci"
	"github.com/danvanton/easy-calibrate/internal/patterns"
	"github.com/danvanton/easy-calibrate/internal/session"
)

// Brightness and Contrast, set before the white balance because they change
// how light every gray is, which the white balance controls can't fix.
//
// Brightness is set so that a dark gray is as light as the standard asks.
// In SDR, Gamma comes before Brightness, see gamma.go.
// Contrast is left alone unless the brightest steps can't be told apart, which
// means detail is lost there; then it is lowered until they can.

// Phases.
const (
	PhaseBrightness = "brightness"
	PhaseContrast   = "contrast"
	PhasePeak       = "peak" // white again, if either was changed
)

const (
	brightnessLevel  = 10.0 // percent, the patch Brightness is set on
	brightnessPass   = 0.15 // share of the target luminance that is close enough
	defaultBrightLog = 0.4  // assumed effect of a click: natural log of the luminance
	minBrightLog     = 0.02 // per click, below which it did nothing
	brightProbe      = 3.0  // most clicks before the effect is known
	brightMax        = 10.0
	maxBrightChanges = 8
	maxBrightTotal   = 5.0   // SDR: clicks from the starting value; needing more means something else is wrong
	floorNits        = 0.003 // black as far as the meter can tell

	clipShare       = 0.92 // a step this close to the one above it is clipped
	clipExpected    = 0.85 // the two steps compared differ at least this much when they aren't
	contrastClicks  = 5.0
	maxContrastDown = 4
)

func isLevels(phase string) bool {
	return phase == PhaseBrightness || phase == PhaseContrast || phase == PhaseGamma
}

// toLevels starts the brightness and contrast part, or the white balance if
// it is turned off.
func toLevels(s *session.Session) {
	s.Cycle = 1
	if !s.Setup.Brightness {
		toNoise(s)
		return
	}
	s.Phase = PhaseContrast
}

// nextLevels moves on from Contrast to Gamma (SDR only) to Brightness, and on
// to the white balance. A monitor's Brightness is how bright it is, so that is
// left alone. Contrast goes first because SDR targets depend on white.
func nextLevels(s *session.Session) {
	switch {
	case s.Phase == PhaseContrast && s.Setup.Format != patterns.HDR10:
		s.Phase = PhaseGamma
	case s.Phase != PhaseBrightness && !s.Setup.Monitor:
		s.Phase = PhaseBrightness
	case len(s.PhaseAdjustments(PhaseBrightness, 1))+len(s.PhaseAdjustments(PhaseContrast, 1))+len(s.PhaseAdjustments(PhaseGamma, 1)) > 0:
		s.Phase = PhasePeak
	default:
		toNoise(s)
	}
}

// enterStep asks what the TV shows for a control that Setup left empty.
func enterStep(s *session.Session, title, control string) Step {
	return Step{Kind: "enter", Phase: s.Phase, Cycle: s.Cycle, Title: title, Controls: []string{control},
		Message: fmt.Sprintf("What does the TV's %s setting say now? Enter it here without changing it, so the app can count from there.", control)}
}

// valueAt is what a control was set to when a reading of this phase was taken,
// and whether that is known.
func valueAt(s *session.Session, control string, r session.Reading) (float64, bool) {
	for _, a := range s.PhaseAdjustments(r.Phase, r.Cycle) {
		if a.Control == control && a.ReadingBefore >= r.ID {
			return a.Before, !a.New
		}
	}
	v, ok := s.Controls[control]
	return v, ok
}

func logNits(y float64) float64 { return math.Log(math.Max(y, floorNits)) }

func brightnessStep(s *session.Session) (Step, bool) {
	p := s.Patch(brightnessLevel)
	step := Step{Phase: s.Phase, Cycle: s.Cycle, Patch: &p, Title: "Set Brightness", Controls: []string{session.Brightness}}
	rs := s.PhaseReadings(s.Phase, s.Cycle)
	adjs := s.PhaseAdjustments(s.Phase, s.Cycle)
	target := TargetY(s, p)

	if s.Stops[stopKey(s)] == "" {
		if len(rs) == 0 || (len(adjs) > 0 && adjs[len(adjs)-1].ReadingAfter == 0) {
			step.Kind = "read"
			step.Message = "The TV's Brightness setting decides how light the dark grays are. " + readFile
			if len(rs) > 0 {
				step.Message = "Keep the same pattern playing and press Read to check your change."
			}
			return step, false
		}
		if target <= 0 {
			s.Stops[stopKey(s)] = StopSkipped
			return Step{}, true
		}
	}

	// How far each reading is off, as the log of its ratio to the target.
	off := func(r session.Reading) float64 { return logNits(r.XYZ.Y) - math.Log(target) }
	if s.Stops[stopKey(s)] != "" {
		if s.Stops[stopKey(s)] != StopSkipped && len(rs) > 0 {
			b := rs[len(rs)-1]
			for _, r := range rs {
				if _, known := valueAt(s, session.Brightness, r); known && math.Abs(off(r)) < math.Abs(off(b))-0.02 {
					b = r
				}
			}
			from := s.Controls[session.Brightness]
			if to, known := valueAt(s, session.Brightness, b); known && from != to {
				step.Kind, step.Title = "adjust", "Set the best Brightness"
				step.Message = "Go back to the value that measured closest."
				step.Changes = []Suggestion{newSuggestion(session.Brightness, from, to, fmt.Sprintf("It measured %s nits there, and the target is %s.", nits(b.XYZ.Y), nits(target)))}
				return step, false
			}
		}
		nextLevels(s)
		return Step{}, true
	}

	last := rs[len(rs)-1]
	if math.Abs(last.XYZ.Y/target-1) <= brightnessPass {
		s.Stops[stopKey(s)] = StopPass
		return Step{}, true
	}
	from, ok := s.Controls[session.Brightness]
	if !ok {
		return enterStep(s, step.Title, session.Brightness), false
	}

	// What a click does here, from the nearest reading at another value.
	perClick, most, tried := defaultBrightLog, brightProbe, false
	nearest := math.Inf(1)
	for _, r := range rs {
		v, known := valueAt(s, session.Brightness, r)
		d := from - v
		if known && d != 0 && math.Abs(d) < nearest {
			nearest = math.Abs(d)
			perClick, most, tried = (logNits(last.XYZ.Y)-logNits(r.XYZ.Y))/d, brightMax, true
		}
	}
	if tried && math.Abs(perClick) < minBrightLog || len(adjs) >= maxBrightChanges {
		s.Stops[stopKey(s)] = StopReach
		return Step{}, true
	}
	delta := math.Round(-off(last) / perClick)
	delta = math.Max(-most, math.Min(most, delta))
	repeat := StopOvershoot
	if to := within(s, session.Brightness, from+delta); to != from+delta {
		delta, repeat = to-from, StopReach
	}
	if s.Setup.Format != patterns.HDR10 {
		start, known := valueAt(s, session.Brightness, rs[0])
		if !known {
			start = from
		}
		if to := math.Max(start-maxBrightTotal, math.Min(start+maxBrightTotal, from+delta)); to != from+delta {
			if (to-from)*delta <= 0 {
				s.Stops[stopKey(s)] = StopFar
				return Step{}, true
			}
			delta, repeat = to-from, StopFar
		}
	}
	for _, r := range rs {
		if v, known := valueAt(s, session.Brightness, r); known && v == from+delta { // also when delta is 0
			s.Stops[stopKey(s)] = repeat
			return Step{}, true
		}
	}
	how := "lighter"
	if off(last) < 0 {
		how = "darker"
	}
	step.Kind = "adjust"
	step.Changes = []Suggestion{newSuggestion(session.Brightness, from, from+delta,
		fmt.Sprintf("%s measures %s nits and should be %s, so the dark parts of the picture are %s than they should be.", p.Name, nits(last.XYZ.Y), nits(target), how))}
	step.Find = "It is the TV's Brightness setting, not Backlight."
	return step, false
}

func nits(y float64) string {
	if y < 10 {
		return fmt.Sprintf("%.2f", y)
	}
	return fmt.Sprintf("%.0f", y)
}

// clipPatches are two bright steps that a TV should show clearly apart: the
// brightest one it can show, and one far enough below it.
func clipPatches(s *session.Session) (hi, lo patterns.Patch, ok bool) {
	hi = s.Patch(100)
	light := func(p patterns.Patch) float64 { return math.Pow(p.Signal, 2.2) }
	if s.Setup.Format == patterns.HDR10 {
		// Closer to its peak a TV compresses HDR on purpose.
		hi = s.Patch(chooseGainLevel(s))
		light = func(p patterns.Patch) float64 { return colorsci.PQToNits(p.Signal) }
	}
	for _, p := range s.Plan() {
		if p.Level < hi.Level && light(p) <= clipExpected*light(hi) {
			lo, ok = p, true
		}
	}
	return hi, lo, ok
}

// clipping is how much of the brighter step's light the darker one already
// has, for the channel where that is most, and that channel.
func clipping(hi, lo session.Reading) (share float64, channel int) {
	h, l := hi.Eval.Balance, lo.Eval.Balance
	for i, v := range [3][2]float64{{h.R, l.R}, {h.G, l.G}, {h.B, l.B}} {
		if top := v[0] * hi.XYZ.Y; top > 0 && v[1]*lo.XYZ.Y/top > share {
			share, channel = v[1]*lo.XYZ.Y/top, i
		}
	}
	return share, channel
}

func contrastStep(s *session.Session) (Step, bool) {
	hi, lo, ok := clipPatches(s)
	if key := stopKey(s); s.Stops[key] != "" || !ok {
		if s.Stops[key] == StopReach {
			// Lowering it didn't help, so put it back.
			adjs := s.PhaseAdjustments(s.Phase, s.Cycle)
			i := slices.IndexFunc(adjs, func(a session.Adjustment) bool { return a.Control == session.Contrast })
			if i >= 0 && !adjs[i].New && s.Controls[session.Contrast] != adjs[i].Before {
				return Step{Kind: "adjust", Phase: s.Phase, Cycle: s.Cycle, Title: "Set Contrast back", Controls: []string{session.Contrast},
					Message: "Lowering Contrast didn't bring the brightest steps apart, so it isn't the cause.",
					Changes: []Suggestion{newSuggestion(session.Contrast, s.Controls[session.Contrast], adjs[i].Before, "This is where it was before.")}}, false
			}
		}
		nextLevels(s)
		return Step{}, true
	}

	// The two readings at each value tried, starting with those already
	// taken before the adjustments.
	type pair struct{ hi, lo *session.Reading }
	var pairs []pair
	adjs := s.PhaseAdjustments(s.Phase, s.Cycle)
	collect := func(from, to int, phases ...string) pair {
		var p pair
		for i := range s.Readings {
			r := &s.Readings[i]
			if r.Color != "" || r.ID < from || (to > 0 && r.ID >= to) || !slices.Contains(phases, r.Phase) {
				continue
			}
			switch r.Level {
			case hi.Level:
				p.hi = r
			case lo.Level:
				p.lo = r
			}
		}
		return p
	}
	start := 0
	for i := 0; i <= len(adjs); i++ {
		if i < len(adjs) && adjs[i].ReadingAfter == start && i > 0 {
			continue // changed again before reading
		}
		end := 0
		if i < len(adjs) {
			end = adjs[i].ReadingAfter
			if end == 0 {
				end = s.LastID() + 1
			}
		}
		phases := []string{PhaseContrast}
		if start == 0 {
			phases = append(phases, PhaseBefore, PhaseWhite)
		}
		pairs = append(pairs, collect(start, end, phases...))
		start = end
	}
	now := pairs[len(pairs)-1]
	// A pair is incomplete when a change came between its readings, or one of
	// them was redone after a change.
	pairs = slices.DeleteFunc(pairs, func(p pair) bool { return p.hi == nil || p.lo == nil })
	step := Step{Phase: s.Phase, Cycle: s.Cycle, Title: "Check Contrast", Controls: []string{session.Contrast}}
	if now.hi == nil || now.lo == nil {
		p := hi
		step.Progress = "1 of 2"
		if now.hi != nil {
			p, step.Progress = lo, "2 of 2"
		}
		step.Kind, step.Patch = "read", &p
		step.Message = "Two bright steps show whether the TV keeps the detail in bright parts. " + readFile
		return step, false
	}

	share, ch := clipping(*now.hi, *now.lo)
	if share < clipShare {
		s.Stops[stopKey(s)] = StopPass
		return Step{}, true
	}
	first, _ := clipping(*pairs[0].hi, *pairs[0].lo)
	if n := len(pairs) - 1; n >= maxContrastDown || (n >= 2 && first-share < 0.01) {
		s.Stops[stopKey(s)] = StopReach
		return Step{}, true
	}
	from, known := s.Controls[session.Contrast]
	if !known {
		return enterStep(s, step.Title, session.Contrast), false
	}
	to := within(s, session.Contrast, from-contrastClicks)
	if to >= from {
		s.Stops[stopKey(s)] = StopReach
		return Step{}, true
	}
	step.Kind, step.Patch = "adjust", &hi
	step.Title = "Lower Contrast"
	step.Find = "It is the TV's Contrast setting."
	step.Changes = []Suggestion{newSuggestion(session.Contrast, from, to,
		fmt.Sprintf("%s has almost as much %s as %s (%.0f%%), so detail in the brightest parts is lost.", lo.Name, []string{"red", "green", "blue"}[ch], hi.Name, share*100))}
	return step, false
}

// peakStep reads white (and for SDR black) again after Brightness, Contrast or Gamma
// changed, because everything else is scored against them.
func peakStep(s *session.Session) (Step, bool) {
	levels := []float64{100}
	if s.Setup.Format != patterns.HDR10 {
		levels = append(levels, 0)
	}
	n := len(s.PhaseReadings(PhasePeak, s.Cycle))
	if n >= len(levels) {
		toNoise(s)
		return Step{}, true
	}
	p := s.Patch(levels[n])
	return Step{Kind: "read", Phase: PhasePeak, Cycle: s.Cycle, Patch: &p, Title: "Measure white again",
		Message:  "The picture settings have changed, so the white balance needs a new white to be scored against. " + readFile,
		Progress: fmt.Sprintf("%d of %d", n+1, len(levels))}, false
}
