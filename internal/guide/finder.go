package guide

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/danvanton/easy-calibrate/internal/colorsci"
	"github.com/danvanton/easy-calibrate/internal/follow"
	"github.com/danvanton/easy-calibrate/internal/patterns"
	"github.com/danvanton/easy-calibrate/internal/session"
)

// The control finder: which gray does each step of a 10- or 20-point white
// balance really change? The menu calls a step "60%", but that need not be the
// pattern with a 60% signal, least of all in HDR. So a few controls are
// lowered at once, finely spaced grays are measured before and after, and the
// change shows where each one works. It is optional, and comes right before
// fine-tuning:
//
//	map?       ask whether to do this first
//	map:base   read the finder video
//	map:nudge  lower four controls
//	map:after  read the finder video again
//	map:back   put the four controls back
//
// Red and blue take turns, so that the controls lowered in one color are far
// apart, and green stays still to compare with.

// PhaseFindAsk is where the user chooses whether to do this.
const PhaseFindAsk = "map?"

const (
	findPrefix = "map:"
	findBase   = findPrefix + "base"
	findNudge  = findPrefix + "nudge"
	findAfter  = findPrefix + "after"
	findBack   = findPrefix + "back"

	nudge        = 10.0 // clicks; down, since a color may have no light left to go up
	minFindShift = 0.01 // log change of a color against green that can't be chance
	findNoise    = 4.0  // times the usual scatter
	findShare    = 0.35 // share of a peak that still belongs to it
	findWeak     = 0.15 // share of the strongest peak below which another isn't one
	sameStep     = 2.5  // percent: a control this close to its name is where it says
	nearStep     = 0.6  // of the distance between controls: a gray further from one has none
	minFindGrays = 12   // grays that both videos must have
)

// nudged are the controls to lower.
func nudged() []string { return []string{"Red 20%", "Blue 40%", "Red 60%", "Blue 80%"} }

func isFinder(phase string) bool {
	return phase == PhaseFindAsk || strings.HasPrefix(phase, findPrefix)
}

// startFine goes to the first gray to fine-tune.
func startFine(s *session.Session) {
	if levels := fineLevels(s); len(levels) > 0 {
		s.Phase = FinePhase(levels[0])
		return
	}
	toColors(s)
}

// offerFinder asks about the finder first, if its video is there and it
// hasn't been done for these controls yet.
func offerFinder(s *session.Session) {
	if f := s.Finder; f != nil && f.Done && f.Points == s.FinePoints || !s.Setup.Videos {
		if f != nil && f.Points != s.FinePoints {
			s.Finder = nil
		}
		startFine(s)
		return
	}
	s.Finder = &session.Finder{Points: s.FinePoints}
	s.Phase = PhaseFindAsk
}

// ChooseFinder answers the question whether to find the controls first.
func ChooseFinder(s *session.Session, run bool) error {
	if s.Phase != PhaseFindAsk {
		return errors.New("the app has already moved on from that step")
	}
	if run {
		s.Phase = findBase
	} else {
		startFine(s)
	}
	return nil
}

func finderVideoOf(s *session.Session) patterns.Video {
	return patterns.FinderVideo(s.Setup.Format, s.Setup.Hold)
}

func finderStep(s *session.Session) (Step, bool) {
	if s.Finder == nil { // can't be, but don't get stuck
		startFine(s)
		return Step{}, true
	}
	step := Step{Phase: s.Phase, Cycle: s.Cycle}
	v := videoOf(finderVideoOf(s))
	switch s.Phase {
	case PhaseFindAsk:
		step.Kind, step.Title = "choose", "Find out what each control changes?"
		step.Message = fmt.Sprintf("Your TV calls these controls 10%%, 20%% and so on, but they may not change the gray with that number, mostly in HDR. The app can find out: you play a video of %d minutes twice, and change four values in between. Without this it goes by the names.", v.Minutes)
	case findBase:
		step.Kind, step.Title, step.Video = "video", "See how the grays are now", v
		step.Progress = "1 of 4"
		step.Message = playVideo(v, "This measures the grays as they are now.")
	case findNudge:
		step.Kind, step.Title, step.Controls, step.Progress = "adjust", "Lower four controls", nudged(), "2 of 4"
		if slices.ContainsFunc(s.PhaseAdjustments(findNudge, s.Cycle), func(a session.Adjustment) bool { return slices.Contains(nudged(), a.Control) }) {
			s.Phase = findAfter
			return Step{}, true
		}
		for _, c := range nudged() {
			to := within(s, c, s.Controls[c]-nudge)
			if to >= s.Controls[c] {
				to = s.Controls[c] - nudge // nothing is left to lower: the message says what to do then
			}
			step.Changes = append(step.Changes, newSuggestion(c, s.Controls[c], to, "This is only a test, to see which grays they change. You put them back afterwards."))
		}
		step.Find = fmt.Sprintf("Open the TV's %d-point white balance menu. Each of these is under its own step.", s.FinePoints)
		step.Message = "If one doesn't go this low, take it as low as it goes, and enter that."
	case findAfter:
		step.Kind, step.Title, step.Video = "video", "See which grays changed", v
		step.Progress = "3 of 4"
		step.Message = playVideo(v, "It is the same video as before.")
	case findBack:
		before := beforeNudge(s)
		for _, c := range nudged() {
			if from, to := s.Controls[c], before[c]; from != to {
				step.Changes = append(step.Changes, newSuggestion(c, from, to, ""))
			}
		}
		if len(step.Changes) == 0 {
			s.Finder.Done = true
			startFine(s)
			return Step{}, true
		}
		step.Kind, step.Title, step.Controls, step.Progress = "adjust", "Put the controls back", nudged(), "4 of 4"
		step.Message = s.Finder.Result + " Now put the four controls back to where they were."
		step.Find = fmt.Sprintf("Open the TV's %d-point white balance menu. Each of these is under its own step.", s.FinePoints)
	default:
		startFine(s)
		return Step{}, true
	}
	return step, false
}

// beforeNudge is what the controls were set to before they were lowered.
func beforeNudge(s *session.Session) map[string]float64 {
	out := map[string]float64{}
	for _, c := range nudged() {
		out[c] = s.Controls[c]
	}
	adjs := s.PhaseAdjustments(findNudge, s.Cycle)
	for i := len(adjs) - 1; i >= 0; i-- { // the first one counts
		if _, ours := out[adjs[i].Control]; ours {
			out[adjs[i].Control] = adjs[i].Before
		}
	}
	return out
}

// skipFinder leaves out the rest of the test. Controls that were lowered
// still have to go back.
func skipFinder(s *session.Session) {
	switch s.Phase {
	case findAfter:
		s.Finder.Result = "The test was skipped, so the app goes by the names of the controls."
		s.Phase = findBack
	default:
		s.Finder.Done = s.Phase == findBack
		startFine(s)
	}
}

// addFinder stores a run of the finder video.
func addFinder(s *session.Session, res follow.Result) error {
	var grays []session.FinderGray
	for _, g := range res.Got {
		if g.Patch.Level < 100 {
			grays = append(grays, session.FinderGray{Level: g.Patch.Level, XYZ: g.XYZ})
		}
	}
	slices.SortFunc(grays, func(a, b session.FinderGray) int { return int(math.Copysign(1, a.Level-b.Level)) })
	if len(grays) < minFindGrays {
		return fmt.Errorf("only %d of %d grays could be read before they were over. The files for a slow meter show each for longer", len(grays), len(patterns.FinderLevels()))
	}
	if s.Phase == findBase {
		s.Finder.Base = grays
		s.Phase = findNudge
		return nil
	}
	s.Finder.After = grays
	finishFinder(s)
	s.Phase = findBack
	return nil
}

// finishFinder works out which gray each control changes.
func finishFinder(s *session.Session) {
	f, before := s.Finder, beforeNudge(s)
	moves := map[string]float64{}
	for _, c := range nudged() {
		moves[c] = s.Controls[c] - before[c]
	}
	found, peaks := findControls(f.Base, f.After, moves, Gamut(s))
	known := map[string]bool{} // from earlier fine-tuning, which says more
	for c := range peaks {
		known[session.SensName(c)] = s.Sensitivity[session.SensName(c)] > 0
	}
	for c, peak := range peaks {
		// Each click's effect, for the first suggestion of fine-tuning.
		name := session.SensName(c)
		if per := 100 * peak / math.Abs(moves[c]); !known[name] && per > minResponse && per < 20 {
			s.Sensitivity[name] = math.Max(s.Sensitivity[name], per) // the stronger of two, so as not to overshoot
		}
	}
	f.Map = nil
	if len(found) < 2 {
		f.Result = "The app couldn't tell which grays changed, so it goes by the names of the controls."
		return
	}
	labels := make([]float64, 0, len(found))
	same := true
	for l, g := range found {
		labels = append(labels, l)
		same = same && math.Abs(g-l) <= sameStep
	}
	if same {
		f.Result = "The controls change the grays they are named after."
		return
	}
	slices.Sort(labels)
	var parts []string
	for _, l := range labels {
		f.Map = append(f.Map, session.ControlGray{Control: l, Gray: found[l]})
		parts = append(parts, fmt.Sprintf("%.0f%% changes the %.0f%% gray", l, found[l]))
	}
	f.Result = "On this TV the controls don't change the grays they are named after: " + strings.Join(parts, ", ") + ". The app takes that into account from here on."
	s.Notes = append(s.Notes, "Fine-tuning controls don't change the grays they are named after: "+strings.Join(parts, ", ")+".")
}

// findControls returns the gray that each control changed most, by the
// control's own percentage, and how big that change was (natural log). moves
// is how far each was turned. Controls that can't be placed for certain are
// left out.
func findControls(base, after []session.FinderGray, moves map[string]float64, g colorsci.Gamut) (map[float64]float64, map[string]float64) {
	var levels []float64
	var change [3][]float64 // each color against green
	for _, b := range base {
		i := slices.IndexFunc(after, func(a session.FinderGray) bool { return a.Level == b.Level })
		if i < 0 || b.XYZ.Y < minColorNits {
			continue
		}
		x, y := colorsci.XYZToRGB(b.XYZ, g), colorsci.XYZToRGB(after[i].XYZ, g)
		if slices.Min(x[:]) <= 0 || slices.Min(y[:]) <= 0 {
			continue
		}
		levels = append(levels, b.Level)
		for c := range change {
			change[c] = append(change[c], math.Log(y[c]/x[c]*x[1]/y[1]))
		}
	}
	found, peaks := map[float64]float64{}, map[string]float64{}
	if len(levels) < minFindGrays-2 {
		return found, peaks
	}
	type lone struct {
		names []string
		p     peak
	}
	var lones []lone
	for c, color := range [3]string{"Red", "", "Blue"} {
		var names []string
		for _, n := range nudged() {
			if color != "" && strings.HasPrefix(n, color) && moves[n] != 0 {
				names = append(names, n)
			}
		}
		if len(names) == 0 || len(names) == 2 && (moves[names[0]] > 0) != (moves[names[1]] > 0) {
			continue
		}
		up := 1.0
		if moves[names[0]] < 0 {
			up = -1
		}
		ps := findPeaks(levels, change[c], up)
		if len(ps) == 1 {
			lones = append(lones, lone{names, ps[0]})
			continue
		}
		if len(ps) != len(names) {
			continue // nothing, or more than was changed
		}
		for i, n := range names {
			if !ps[i].cut {
				found[controlLevel(n)], peaks[n] = ps[i].at, ps[i].height
			}
		}
	}
	// A color with one change out of two: it is the control that it would be
	// by what the other color showed.
	known := placesOf(found)
	for _, l := range lones {
		if len(known) == 0 || l.p.cut {
			continue
		}
		best := l.names[0]
		for _, n := range l.names[1:] {
			if math.Abs(grayOf(known, controlLevel(n))-l.p.at) < math.Abs(grayOf(known, controlLevel(best))-l.p.at) {
				best = n
			}
		}
		found[controlLevel(best)], peaks[best] = l.p.at, l.p.height
	}
	// Higher controls change lighter grays. Anything else is a mistake.
	places := placesOf(found)
	for i := 1; i < len(places); i++ {
		if places[i].Gray <= places[i-1].Gray {
			return map[float64]float64{}, peaks
		}
	}
	return found, peaks
}

func placesOf(found map[float64]float64) []session.ControlGray {
	var out []session.ControlGray
	for l, g := range found {
		out = append(out, session.ControlGray{Control: l, Gray: g})
	}
	slices.SortFunc(out, func(a, b session.ControlGray) int { return int(math.Copysign(1, a.Control-b.Control)) })
	return out
}

// peak is a stretch of grays that changed.
type peak struct {
	at, height float64
	cut        bool // it may go on beyond the grays that were measured
}

// findPeaks finds the stretches of grays that changed in the direction of up,
// dark to light. What changed everywhere, such as the TV warming up, doesn't
// count.
func findPeaks(levels, change []float64, up float64) []peak {
	v := make([]float64, len(change))
	mid := median(change)
	for i, c := range change {
		v[i] = up * (c - mid)
	}
	away := make([]float64, len(v))
	for i := range v {
		away[i] = math.Abs(v[i])
	}
	slices.Sort(away)
	scatter := away[len(away)/4] // a quarter of the grays changed less than this
	floor := max(minFindShift, findNoise*scatter, findWeak*slices.Max(v))
	var out []peak
	for i := 0; i < len(v); {
		if v[i] < floor {
			i++
			continue
		}
		j, top := i, i
		for ; j < len(v) && v[j] >= floor; j++ {
			if v[j] > v[top] {
				top = j
			}
		}
		sum, weighted := 0.0, 0.0
		for k := i; k < j; k++ {
			if v[k] >= findShare*v[top] {
				sum, weighted = sum+v[k], weighted+v[k]*levels[k]
			}
		}
		out = append(out, peak{at: weighted / sum, height: v[top], cut: v[0] >= findShare*v[top] && i == 0 || v[len(v)-1] >= findShare*v[top] && j == len(v)})
		i = j
	}
	return out
}

func median(v []float64) float64 {
	s := slices.Clone(v)
	slices.Sort(s)
	return (s[len(s)/2] + s[(len(s)-1)/2]) / 2
}

// controlLevel is the percentage in a control's name, such as "Red 20%".
func controlLevel(name string) float64 {
	l, _ := phaseLevel(finePrefix + strings.TrimSuffix(name[strings.LastIndex(name, " ")+1:], "%"))
	return l
}

// grayOf is the gray that the control with a percentage changes: in between
// those that were measured, and on in the same way past the last.
func grayOf(places []session.ControlGray, control float64) float64 {
	if len(places) == 0 {
		return control
	}
	a, b := session.ControlGray{}, places[0]
	for _, p := range places[1:] {
		if control <= b.Control {
			break
		}
		a, b = b, p
	}
	return a.Gray + (control-a.Control)*(b.Gray-a.Gray)/(b.Control-a.Control)
}

// fineControl is the control, by the percentage in its name, that changes a
// gray; false if there is none close enough. Without a finished test, that is
// the one named after it.
func fineControl(s *session.Session, gray float64) (float64, bool) {
	spacing := 100 / float64(s.FinePoints)
	var places []session.ControlGray
	if f := s.Finder; f != nil && f.Points == s.FinePoints {
		places = f.Map
	}
	if len(places) == 0 {
		n := gray / spacing
		return gray, gray > 0 && math.Abs(n-math.Round(n)) < 1e-6
	}
	best, off, gap := 0.0, math.Inf(1), spacing
	for i := 1; i <= s.FinePoints; i++ {
		c := float64(i) * spacing
		at := grayOf(places, c)
		if d := math.Abs(at - gray); d < off {
			best, off, gap = c, d, at-grayOf(places, c-spacing)
		}
	}
	return best, gray > 0 && off <= nearStep*max(gap, 1)
}
