package guide

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/danvanton/easy-calibrate/internal/colorsci"
	"github.com/danvanton/easy-calibrate/internal/patterns"
	"github.com/danvanton/easy-calibrate/internal/session"
)

// The color part of the guidance. After the grayscale is done it reads the
// White reference, then works through each color with the TV's color tuner
// (Hue, Saturation, Brightness). Each color is its own phase, "color:Red".
//
// The app predicts what every possible change would do to the error, from
// what each control has been seen to do so far, and suggests the best one.
// TVs disagree on which way Hue turns, so that is learned too.

const colorPrefix = "color:"

// Color stop reasons.
const (
	StopReach   = "reach"
	StopSkipped = "skipped"
)

const (
	minColorGain = 0.15 // predicted or seen delta E drop that makes a change worth it
	probeClicks  = 5    // most clicks to move a control before its effect is known
	maxClicks    = 20
	noShift      = 0.5  // CIELAB distance that readings of one color can drift
	clearShift   = 1.5  // a change that should have moved a color by this much would show
	wideSat      = 20.0 // percent: a monitor color this much too strong comes from a wide color space
)

// defaultResponse is assumed for a control until it has been tried.
var defaultResponse = map[string]session.Response{
	"Hue":        {H: 0.5},
	"Saturation": {C: 0.8},
	"Brightness": {L: 0.4},
}

// ColorPhase is the phase name for one color.
func ColorPhase(color string) string { return colorPrefix + color }

func phaseColor(phase string) (string, bool) { return strings.CutPrefix(phase, colorPrefix) }

// stopKey is where the current phase and round's stop reason is kept.
func stopKey(s *session.Session) string { return fmt.Sprintf("%s/%d", s.Phase, s.Cycle) }

// toColors moves on from the grayscale: to the colors, or the final sweep.
func toColors(s *session.Session) {
	if s.Setup.Color {
		s.Phase, s.Cycle = ColorPhase(patterns.ColorWhite), 1
		return
	}
	s.Phase = PhaseSweep
}

func nextColor(s *session.Session, color string) {
	if touchingUp(s) {
		nextTouchUp(s, color)
		return
	}
	if color == patterns.ColorWhite {
		s.Phase = ColorPhase(patterns.ColorNames[0])
		return
	}
	for i, c := range patterns.ColorNames[:len(patterns.ColorNames)-1] {
		if c == color {
			s.Phase = ColorPhase(patterns.ColorNames[i+1])
			return
		}
	}
	s.Phase = PhaseSweep
}

// Skip leaves the current color or gray step as it is, or all that remain of
// that kind. For Gamma, one means that there is no other choice to try. In the 2-point white balance it leaves all of that as it is.
// phase must be the current one, so a repeated tap can't skip two.
func Skip(s *session.Session, phase string, all bool) error {
	color, isColor := phaseColor(phase)
	_, isFine := phaseLevel(phase)
	switch {
	case isFinder(phase) && phase != PhaseFindAsk && s.Phase == phase:
		skipFinder(s)
		return nil
	case !isColor && !isFine && !isWhiteBalance(phase) && !isLevels(phase):
		return errors.New("only adjustments can be skipped")
	case s.Phase != phase:
		return errors.New("the app has already moved on from that step")
	case color == patterns.ColorWhite && !all:
		return errors.New("the white reference can't be skipped on its own")
	case phase == PhaseGamma && !all:
		// No other choice is left to try: the best one so far is set again.
		s.Stops[stopKey(s)] = StopReach
		return nil
	case isLevels(phase):
		s.Stops[stopKey(s)] = StopSkipped
		nextLevels(s)
		return nil
	case isWhiteBalance(phase):
		skipWhiteBalance(s)
		return nil
	}
	for {
		if key := stopKey(s); s.Phase != ColorPhase(patterns.ColorWhite) && s.Stops[key] == "" {
			s.Stops[key] = StopSkipped
		}
		if isColor {
			nextColor(s, color)
			color, isColor = phaseColor(s.Phase)
			if !all || !isColor {
				return nil
			}
			continue
		}
		nextFine(s)
		if _, isFine = phaseLevel(s.Phase); !all || !isFine {
			return nil
		}
	}
}

// colorWhiteY is the newest luminance of the White color patch, or 0.
func colorWhiteY(s *session.Session) float64 {
	for i := len(s.Readings) - 1; i >= 0; i-- {
		if s.Readings[i].Color == patterns.ColorWhite {
			return s.Readings[i].XYZ.Y
		}
	}
	return 0
}

// colorLab returns a color reading and its target in CIELAB, and the target
// as XYZ. The target is scaled to the measured White patch. Like the grays,
// SDR colors are scored relative to peak white. HDR10 colors are scored
// relative to the White patch (about 92 nits): against a 1000 nit peak they
// would be so dark that real errors would hardly count.
func colorLab(s *session.Session, p patterns.Patch, c colorsci.XYZ) (got, want colorsci.LCh, target colorsci.XYZ) {
	ref := colorWhiteY(s)
	if ref <= 0 { // no reference: leave luminance out
		ref = c.Y / p.Rel.Y
	}
	if ref <= 0 {
		ref = 1
	}
	white := ref
	if s.Setup.Format != patterns.HDR10 {
		white = math.Max(white, measuredY(s, 100))
	}
	w := colorsci.D65(white)
	target = p.Rel.Scale(ref)
	return colorsci.ToLab(c, w).LCh(), colorsci.ToLab(target, w).LCh(), target
}

func evaluateColor(s *session.Session, p patterns.Patch, c colorsci.XYZ) session.Eval {
	got, want, target := colorLab(s, p, c)
	x, y := c.Chromaticity()
	if !(target.Y > 0) { // white read as black, so there is nothing to score against
		return session.Eval{Y: c.Y, X: x, Yc: y}
	}
	tx, ty := target.Chromaticity()
	return session.Eval{
		DE: colorsci.DeltaE2000(want.Lab(), got.Lab()), Y: c.Y, X: x, Yc: y,
		TargetY: target.Y, LumErrPct: (c.Y - target.Y) / target.Y * 100,
		TargetX: tx, TargetYc: ty,
		SatPct: (got.C - want.C) / want.C * 100, HueDeg: colorsci.HueDiff(got.H, want.H),
	}
}

func colorStep(s *session.Session, color string) (Step, bool) {
	phase := s.Phase
	p, ok := s.ColorPatch(color)
	if !ok {
		s.Phase = PhaseSweep
		return Step{}, true
	}
	rs := s.PhaseReadings(phase, s.Cycle)
	if color == patterns.ColorWhite {
		if len(rs) > 0 {
			nextColor(s, color)
			return Step{}, true
		}
		return Step{Kind: "read", Phase: phase, Cycle: 1, Patch: &p, Title: "Measure white for the colors",
			Message: "The grayscale is done; now the colors. Press Read when the file is playing. Colors are scored against this white."}, false
	}

	step := Step{Phase: phase, Cycle: s.Cycle, Patch: &p, Title: "Adjust " + color, Controls: s.Setup.ColorControls(color)}
	for i, c := range patterns.ColorNames {
		if c == color {
			step.Progress = fmt.Sprintf("color %d of %d", i+1, len(patterns.ColorNames))
		}
	}

	goal := Goal(s)
	if touchingUp(s) {
		step.Title, step.Progress = "Touch up "+color, ""
		if n := len(s.TouchUp.Colors); n > 1 {
			step.Progress = fmt.Sprintf("color %d of %d", slices.Index(s.TouchUp.Colors, color)+1, n)
		}
		goal = math.Max(goal, s.TouchUp.Was[color]+touchSlack)
	}

	if s.Stops[stopKey(s)] != "" {
		// Finished: if an earlier reading was better, go back to its values.
		if step.Changes = settle(s, color, step.Controls, rs); len(step.Changes) > 0 {
			step.Kind = "adjust"
			step.Title = "Set the best " + strings.ToLower(color)
			step.Message = "The last changes didn't help, so go back to the values that measured best."
			return step, false
		}
		nextColor(s, color)
		return Step{}, true
	}

	adjs := s.PhaseAdjustments(phase, s.Cycle)
	if len(rs) == 0 || (len(adjs) > 0 && adjs[len(adjs)-1].ReadingAfter == 0) {
		step.Kind = "read"
		step.Message = readFile
		if len(rs) > 0 {
			step.Message = "Keep the same pattern playing and press Read to check your change."
		}
		return step, false
	}

	learnColor(s, phase, p)
	last := rs[len(rs)-1]
	sug, gain := suggestColor(s, p, last)
	reason := tuneStop(s, rs, len(adjs), gain, goal)
	if reason == "" && touchingUp(s) && len(adjs) >= touchMost {
		reason = StopLimit
	}
	if reason != "" {
		s.Stops[stopKey(s)] = reason
		return Step{}, true
	}
	ev := last.Eval
	step.Eval, step.Pass = &ev, ev.DE < s.Setup.PassDE
	if slices.ContainsFunc(step.Controls, func(c string) bool { _, ok := s.Controls[c]; return !ok }) {
		// Taking them to be 0 would make a monitor that starts at 50 seem to
		// take 50 clicks for the first change.
		step.Kind = "enter"
		step.Message = "Open the TV's color tuner (in its calibration or expert picture settings), pick " + color +
			", and enter what it says now without changing it, so the app can count from there. Many monitors start at 50, not 0." + wideNote(s, rs[0].Eval)
		return step, false
	}
	step.Kind, step.Changes = "adjust", []Suggestion{sug}
	step.Find = "Open the TV's color tuner (in its calibration or expert picture settings), and pick " + color + "."
	step.Message = StatusLine(ev, s.Setup.PassDE) + wideNote(s, rs[0].Eval)
	if gs := groups(s, phase, s.Cycle); len(gs) > 0 && len(gs[len(gs)-1].from) > 1 {
		step.Message += " Several settings changed before that reading, so the app can't tell what each one did. Change only this one now."
	}
	return step, false
}

// wideNote warns that a monitor shows a color far outside sRGB. Hue and
// Saturation hardly bring that in: on an AORUS FV43U, green went from 44 to
// 28 % too strong and got 15 % darker.
func wideNote(s *session.Session, first session.Eval) string {
	if !s.Setup.Monitor || first.SatPct < wideSat {
		return ""
	}
	return " The monitor shows this color much stronger than sRGB, and Hue and Saturation usually can't fully fix that. It works better to skip the colors, choose sRGB in the monitor's Color Space setting if it has one, and start again. Or, on Windows 11, choose “Leave the monitor's controls alone” in Setup."
}

// tuneStop applies the stop rule to one color or fine-tuned gray step. gain is
// the predicted drop in error from the best single change.
func tuneStop(s *session.Session, rs []session.Reading, changes int, gain, goal float64) string {
	n := len(rs)
	de := rs[n-1].Eval.DE
	pass := de < s.Setup.PassDE
	switch {
	case de < goal:
		return StopPass
	case pass && s.Noise > 0 && de <= s.Noise:
		return StopNoise
	case gain < minColorGain && pass:
		return StopOvershoot
	case gain < minColorGain:
		return StopReach
	}
	// Progress: compare the best of the last few changes with the best before
	// them. One wrong move is normal (it teaches the app which way a control
	// turns), so allow more of them while it is still out of target.
	window, need := 3, minColorGain
	if _, fine := phaseLevel(s.Phase); pass && (fine || s.Setup.Level != session.Thorough) {
		window, need = 2, MinGain
	}
	if n > window && best(rs[:n-window]).Eval.DE-best(rs[n-window:]).Eval.DE < need {
		if best(rs).Eval.DE < s.Setup.PassDE {
			return StopFlat
		}
		return StopReach
	}
	if changes >= MaxAdjustments {
		return StopLimit
	}
	return ""
}

func best(rs []session.Reading) session.Reading {
	b := rs[0]
	for _, r := range rs[1:] {
		if r.Eval.DE < b.Eval.DE {
			b = r
		}
	}
	return b
}

// restore suggests the changes needed to get back to the control values of the
// best reading, if the last reading was clearly worse. After a skip the
// controls are left alone.
func restore(s *session.Session, name string, controls []string, rs []session.Reading) (out []Suggestion) {
	if len(rs) == 0 || s.Stops[stopKey(s)] == StopSkipped {
		return nil
	}
	b, last := best(rs), rs[len(rs)-1]
	if last.Eval.DE-b.Eval.DE <= math.Max(minColorGain, s.Noise) {
		return nil
	}
	for _, control := range controls {
		for _, a := range s.PhaseAdjustments(s.Phase, s.Cycle) {
			// The first change after the best reading holds the value it had then.
			if a.Control != control || a.ReadingBefore < b.ID {
				continue
			}
			if from := s.Controls[control]; from != a.Before {
				out = append(out, newSuggestion(control, from, a.Before,
					fmt.Sprintf("%s measured %.1f with these values and %.1f now.", name, b.Eval.DE, last.Eval.DE)))
			}
			break
		}
	}
	return out
}

func newSuggestion(control string, from, to float64, why string) Suggestion {
	verb := "Raise"
	if to < from {
		verb = "Lower"
	}
	return Suggestion{Control: control, From: from, To: to, Delta: to - from, Why: why,
		Text: fmt.Sprintf("%s %s by %s (from %s to %s).", verb, control, fmtNum(math.Abs(to-from)), fmtNum(from), fmtNum(to))}
}

// suggestColor predicts the error after every single-control change and picks
// the best. It also returns the predicted drop in error, 0 if none helps.
func suggestColor(s *session.Session, p patterns.Patch, r session.Reading) (Suggestion, float64) {
	got, want, _ := colorLab(s, p, r.XYZ)
	now := colorsci.DeltaE2000(want.Lab(), got.Lab())
	bestDE, control, delta := now, "", 0.0
	for _, c := range s.Setup.ColorControls(p.Color) {
		resp, known := response(s, c)
		end := limitOf(s, c)
		limit := probeClicks
		if known {
			limit = maxClicks
		}
		for n := 1; n <= limit; n++ {
			for _, d := range []float64{float64(n), float64(-n)} {
				to := s.Controls[c] + d
				if (d > 0 && end.Up != nil && to > *end.Up) || (d < 0 && end.Down != nil && to < *end.Down) {
					continue
				}
				if de := colorsci.DeltaE2000(want.Lab(), moved(got, resp, d).Lab()); de < bestDE-1e-9 {
					bestDE, control, delta = de, c, d
				}
			}
		}
	}
	if control == "" {
		return Suggestion{}, 0
	}
	why := describeColor(p.Color, r.Eval) + atEnd(s, p.Color, r.Eval)
	if _, known := response(s, control); !known && strings.HasSuffix(control, " Hue") {
		why += " TVs differ in which way Hue turns, so this first change also shows the app the direction."
	}
	from := s.Controls[control]
	return newSuggestion(control, from, from+delta, why), now - bestDE
}

// atEnd says why the app doesn't ask for more or less Brightness.
func atEnd(s *session.Session, color string, e session.Eval) string {
	c := color + " Brightness"
	if !slices.Contains(s.Setup.ColorControls(color), c) {
		return ""
	}
	l, now := endOf(s, c), s.Controls[c]
	switch {
	case e.LumErrPct >= 2 && l.Down != nil && now <= *l.Down:
		return " Its Brightness is as low as your TV goes, so the other settings have to help."
	case e.LumErrPct <= -2 && l.Up != nil && now >= *l.Up:
		return " Its Brightness is as high as your TV goes, so the other settings have to help."
	}
	return ""
}

func moved(c colorsci.LCh, r session.Response, clicks float64) colorsci.LCh {
	return colorsci.LCh{L: c.L + clicks*r.L, C: math.Max(0, c.C+clicks*r.C), H: c.H + clicks*r.H}
}

// response is what one click of a control does, and whether that has been
// measured on this TV or is only assumed.
func response(s *session.Session, control string) (session.Response, bool) {
	if r, ok := s.Response[control]; ok {
		return r, true
	}
	return defaultResponse[control[strings.LastIndex(control, " ")+1:]], false
}

// learnColor updates the responses from changes read since the last call. The
// first measurement replaces the assumption; later ones are blended in, and
// count for more the more clicks they moved.
func learnColor(s *session.Session, phase string, p patterns.Patch) {
	for _, g := range newGroups(s, phase, s.Cycle) {
		if len(g.from) != 1 {
			continue // several controls at once can't be told apart
		}
		control := slices.Collect(maps.Keys(g.from))[0]
		if !strings.HasPrefix(control, p.Color+" ") {
			continue
		}
		clicks := g.to[control] - g.from[control]
		b, _, _ := colorLab(s, p, g.before.XYZ)
		a, _, _ := colorLab(s, p, g.after.XYZ)
		obs := session.Response{L: (a.L - b.L) / clicks, C: (a.C - b.C) / clicks, H: colorsci.HueDiff(a.H, b.H) / clicks}
		if old, known := response(s, control); known {
			if colorShift(b, a) < noShift && math.Abs(clicks)*colorShift(b, moved(b, old, 1)) >= clearShift {
				// It worked before, so it has run out. What a click did up to there still holds.
				limitColor(s, control, g.from[control], clicks > 0)
				continue
			}
			n := math.Abs(clicks)
			w := n / (n + 1)
			obs = session.Response{L: old.L + w*(obs.L-old.L), C: old.C + w*(obs.C-old.C), H: old.H + w*(obs.H-old.H)}
		}
		s.Response[control] = obs
	}
}

// colorShift is how far apart two colors are in CIELAB.
func colorShift(a, b colorsci.LCh) float64 {
	x, y := a.Lab(), b.Lab()
	return math.Sqrt((x.L-y.L)*(x.L-y.L) + (x.A-y.A)*(x.A-y.A) + (x.B-y.B)*(x.B-y.B))
}

// limitColor records that moving a control past at did nothing.
func limitColor(s *session.Session, control string, at float64, up bool) {
	l := s.Limits[control]
	switch {
	case up && (l.Down == nil || at >= *l.Down): // else it only came back from beyond the other limit
		l.Up = &at
	case !up && (l.Up == nil || at <= *l.Up):
		l.Down = &at
	default:
		return
	}
	if s.Limits == nil {
		s.Limits = map[string]session.Limit{}
	}
	s.Limits[control] = l
}

// neighbors are the colors next to each color in CIELAB hue: a smaller hue
// angle leans toward the first, a larger one toward the second.
var neighbors = map[string][2]string{
	"Red":     {"magenta", "yellow"},
	"Yellow":  {"red", "green"},
	"Green":   {"yellow", "cyan"},
	"Cyan":    {"green", "blue"},
	"Blue":    {"cyan", "magenta"},
	"Magenta": {"blue", "red"},
}

// describeColor says in plain words what is off about a color.
func describeColor(color string, e session.Eval) string {
	var parts []string
	if math.Abs(e.HueDeg) >= 1 {
		side := neighbors[color][0]
		if e.HueDeg > 0 {
			side = neighbors[color][1]
		}
		parts = append(parts, "leans toward "+side)
	}
	if math.Abs(e.SatPct) >= 1.5 {
		word := "too strong"
		if e.SatPct < 0 {
			word = "too weak"
		}
		parts = append(parts, fmt.Sprintf("is %.0f%% %s", math.Abs(e.SatPct), word))
	}
	if math.Abs(e.LumErrPct) >= 2 {
		word := "too bright"
		if e.LumErrPct < 0 {
			word = "too dark"
		}
		parts = append(parts, fmt.Sprintf("is %.0f%% %s", math.Abs(e.LumErrPct), word))
	}
	switch len(parts) {
	case 0:
		return color + " is close."
	case 1:
		return color + " " + parts[0] + "."
	}
	return color + " " + strings.Join(parts[:len(parts)-1], ", ") + " and " + parts[len(parts)-1] + "."
}
