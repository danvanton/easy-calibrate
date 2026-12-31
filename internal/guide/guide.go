// Package guide is the step-by-step grayscale guidance: it decides what the
// user does next (play a file, read, change a TV control), suggests which
// control to move and by how much, and decides when to stop.
//
// The flow for 2-point white balance:
//
//	before  (optional) read every gray step, for the before/after report
//	white   (if there was no before sweep) read 100 % once, for the
//	        reference white that delta E is scored against
//	noise   read the Gain patch three times to learn the meter's noise
//	gain    adjust Gain on a bright patch until the stop rule ends it
//	offset  adjust Offset on a dark patch until the stop rule ends it
//	        then back to gain for another round if Gain no longer passes
//	        (at most MaxCycles rounds, because Gain and Offset interact)
//	best    if the rounds ran out, set the controls back to the best round
//	fine?  ask whether to fine-tune each gray step
//	fine:* (optional) adjust each gray step with 10- or 20-point white balance
//	color:* (optional) adjust Hue, Saturation and Brightness of each color
//	sweep   read every gray step (and color) again
//	done    report
package guide

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/danvanton/easy-calibrate/internal/colorsci"
	"github.com/danvanton/easy-calibrate/internal/patterns"
	"github.com/danvanton/easy-calibrate/internal/session"
)

// Phases.
const (
	PhaseBefore = "before"
	PhaseWhite  = "white"
	PhaseNoise  = "noise"
	PhaseGain   = "gain"
	PhaseOffset = "offset"
	PhaseBest   = "best" // after a tradeoff stop: dial in the best round's values
	PhaseSweep  = "sweep"
	PhaseDone   = "done"
)

// Tuning constants. MinGain and the defaults below are starting points, to
// be tuned with real sessions (see the plan doc).
const (
	NoiseReads      = 3
	MinGain         = 0.3 // delta E drop over the last two adjustments below which progress is "flat"
	MaxCycles       = 3
	MaxAdjustments  = 12 // per phase and round, a safety net for Thorough
	ThoroughGoal    = 1.0
	DefaultGainSens = 1.0 // percent of channel balance per click, before any are learned
	DefaultOffSens  = 1.5
)

// Stop reasons.
const (
	StopPass      = "pass"
	StopOvershoot = "overshoot"
	StopNoise     = "noise"
	StopFlat      = "flat"
	StopTradeoff  = "tradeoff"
	StopLimit     = "limit"
)

// StopMessage is the plain-words explanation of a stop reason.
func StopMessage(reason string) string {
	switch reason {
	case StopPass:
		return "Within target."
	case StopOvershoot:
		return "Good enough: one more click would overshoot and make it worse."
	case StopNoise:
		return "Good enough: further changes are smaller than your meter can see."
	case StopFlat:
		return "Good enough: the last changes barely helped, so more tweaking isn't worth the time."
	case StopTradeoff:
		return "Gain and Offset are trading error back and forth, so the app kept the best overall set."
	case StopReach:
		return "This is as close as the TV's own controls get it."
	case StopSkipped:
		return "Skipped."
	case StopLimit:
		return "Stopped after many adjustments on this patch."
	}
	return reason
}

// Suggestion is one control change to make.
type Suggestion struct {
	Control string  `json:"control"`
	From    float64 `json:"from"`
	To      float64 `json:"to"`
	Delta   float64 `json:"delta"`
	Why     string  `json:"why"`
	Text    string  `json:"text"` // "Lower Blue Gain by 2 (from 0 to -2)."
}

// Step is what the UI shows next.
type Step struct {
	Kind       string          `json:"kind"` // read, adjust, choose, done
	Phase      string          `json:"phase"`
	Cycle      int             `json:"cycle"`
	Patch      *patterns.Patch `json:"patch,omitempty"`
	Title      string          `json:"title"`
	Message    string          `json:"message"`
	Suggestion *Suggestion     `json:"suggestion,omitempty"`
	Eval       *session.Eval   `json:"eval,omitempty"`
	Pass       bool            `json:"pass"`
	Progress   string          `json:"progress,omitempty"` // "3 of 11"
	Controls   []string        `json:"controls,omitempty"` // color phases: the controls that can be changed
	Where      *Where          `json:"where,omitempty"`    // menu directions, for TVs with a profile
}

// Gamut picks the RGB primaries for balance: Rec.2020 for HDR10, Rec.709 for SDR.
func Gamut(s *session.Session) colorsci.Gamut {
	if s.Setup.Format == patterns.HDR10 {
		return colorsci.Rec2020
	}
	return colorsci.Rec709
}

// Evaluate turns XYZ into numbers for a patch.
func Evaluate(s *session.Session, p patterns.Patch, c colorsci.XYZ) session.Eval {
	if p.Color != "" && p.Color != patterns.ColorWhite {
		return evaluateColor(s, p, c)
	}
	x, y := c.Chromaticity()
	e := session.Eval{
		DE: colorsci.GrayDeltaE2000Ref(c, measuredY(s, 100)), Balance: colorsci.RGBBalance(c, Gamut(s)),
		CCT: colorsci.CCT(c), Y: c.Y, X: x, Yc: y,
	}
	if t := TargetY(s, p); t > 0 {
		e.TargetY = t
		e.LumErrPct = (c.Y - t) / t * 100
	}
	return e
}

// TargetY is the target luminance for a gray patch, or 0 when it can't be known
// yet (SDR needs the measured white and black).
func TargetY(s *session.Session, p patterns.Patch) float64 {
	if s.Setup.Format == patterns.HDR10 {
		t := colorsci.PQToNits(p.Signal)
		if peak := measuredY(s, 100); peak > 0 {
			// Above the TV's peak it tone maps; the target is its own peak.
			t = math.Min(t, peak)
		}
		return t
	}
	white := measuredY(s, 100)
	if white <= 0 {
		return 0
	}
	black := math.Max(measuredY(s, 0), 0)
	switch s.Setup.SDRGamma {
	case "2.2":
		return colorsci.PowerGamma(p.Signal, 2.2, white, black)
	case "2.4":
		return colorsci.PowerGamma(p.Signal, 2.4, white, black)
	}
	return colorsci.BT1886(p.Signal, white, black)
}

// measuredY returns the newest reading's luminance at a level (sweep, before
// and white phases), or 0.
func measuredY(s *session.Session, level float64) float64 {
	for i := len(s.Readings) - 1; i >= 0; i-- {
		r := s.Readings[i]
		if r.Color == "" && math.Abs(r.Level-level) < 0.01 && (r.Phase == PhaseSweep || strings.HasPrefix(r.Phase, finePrefix) || r.Phase == PhaseBefore || r.Phase == PhaseWhite) {
			return r.XYZ.Y
		}
	}
	return 0
}

// Goal is the delta E the loop aims for.
func Goal(s *session.Session) float64 {
	if s.Setup.Level == session.Thorough {
		return math.Min(ThoroughGoal, s.Setup.PassDE)
	}
	return s.Setup.PassDE
}

// Begin moves a new session to its first phase.
func Begin(s *session.Session) {
	if s.Setup.BeforeSweep {
		s.Phase = PhaseBefore
	} else {
		s.Phase = PhaseWhite
	}
}

// Next works out the next step and advances phases when one is finished. It
// may change the session (phase, stops), so save it afterwards.
func Next(s *session.Session) Step {
	for i := 0; i < 20; i++ { // phases can finish without new input; loop until a step needs the user
		st, advanced := next(s)
		if !advanced {
			st.Where = where(s, st)
			if st.Kind == "read" && s.Redoing == st.Phase {
				st.Message = redoMessage(s, st.Patch)
			}
			return st
		}
	}
	return Step{Kind: "done", Phase: s.Phase, Title: "Done"}
}

func next(s *session.Session) (Step, bool) {
	if color, ok := phaseColor(s.Phase); ok {
		return colorStep(s, color)
	}
	if level, ok := phaseLevel(s.Phase); ok {
		return fineStep(s, level)
	}
	switch s.Phase {
	case "":
		Begin(s)
		return Step{}, true
	case PhaseBefore, PhaseSweep:
		return sweepStep(s)
	case PhaseWhite:
		return whiteStep(s)
	case PhaseNoise:
		return noiseStep(s)
	case PhaseGain, PhaseOffset:
		return loopStep(s)
	case PhaseBest:
		return bestStep(s)
	case PhaseFineAsk:
		return fineAskStep(s), false
	default:
		if s.End == nil {
			s.Finish()
		}
		return Step{Kind: "done", Phase: PhaseDone, Title: "Calibration finished",
			Message: "Your TV has been measured again with the new settings. See the report below."}, false
	}
}

func sweepStep(s *session.Session) (Step, bool) {
	plan := s.FullPlan()
	type key struct {
		level float64
		color string
	}
	done := map[key]bool{}
	for _, r := range s.Readings {
		if r.Phase == s.Phase && (r.Phase != PhaseSweep || r.ID > s.SweepFrom) {
			done[key{r.Level, r.Color}] = true
		}
	}
	for i, p := range plan {
		if done[key{p.Level, p.Color}] {
			continue
		}
		p := p
		title := "Measure before adjusting"
		if s.Phase == PhaseSweep {
			title = "Final sweep"
		}
		return Step{
			Kind: "read", Phase: s.Phase, Cycle: s.Cycle, Patch: &p, Title: title,
			Message:  fmt.Sprintf("Play “%s” on the TV, wait for it to settle, then press Read.", p.File),
			Progress: fmt.Sprintf("%d of %d", i+1, len(plan)),
		}, false
	}
	if s.Phase == PhaseBefore {
		s.Phase = PhaseNoise
	} else {
		s.Phase = PhaseDone
	}
	return Step{}, true
}

func whiteStep(s *session.Session) (Step, bool) {
	if len(s.PhaseReadings(PhaseWhite, s.Cycle)) > 0 {
		s.Phase = PhaseNoise
		return Step{}, true
	}
	p := s.Patch(100)
	return Step{
		Kind: "read", Phase: PhaseWhite, Cycle: s.Cycle, Patch: &p, Title: "Measure peak white",
		Message: fmt.Sprintf("Play “%s”, then press Read. Errors are scored against your TV's own white, so the app needs it first.", p.File),
	}, false
}

func noiseStep(s *session.Session) (Step, bool) {
	rs := s.PhaseReadings(PhaseNoise, 1)
	p := s.Patch(s.Setup.GainLevel)
	if len(rs) < NoiseReads {
		return Step{
			Kind: "read", Phase: PhaseNoise, Cycle: 1, Patch: &p, Title: "Check meter noise",
			Message: fmt.Sprintf("Play “%s”. Keep the meter still: it will read %d times to learn how steady it is (reading %d of %d).",
				p.File, NoiseReads, len(rs)+1, NoiseReads),
			Progress: fmt.Sprintf("%d of %d", len(rs)+1, NoiseReads),
		}, false
	}
	lo, hi := math.Inf(1), math.Inf(-1)
	for _, r := range rs {
		lo = math.Min(lo, r.Eval.DE)
		hi = math.Max(hi, r.Eval.DE)
	}
	s.Noise = hi - lo
	s.Phase = PhaseGain
	s.Cycle = 1
	return Step{}, true
}

func loopStep(s *session.Session) (Step, bool) {
	phase, cycle := s.Phase, s.Cycle
	level := s.Setup.GainLevel
	kind := "Gain"
	if phase == PhaseOffset {
		level = s.Setup.OffsetLevel
		kind = "Offset"
	}
	p := s.Patch(level)
	rs := s.PhaseReadings(phase, cycle)
	adjs := s.PhaseAdjustments(phase, cycle)
	title := fmt.Sprintf("Adjust %s (round %d)", kind, cycle)

	// Need a fresh reading: none yet, or the last change hasn't been read.
	if len(rs) == 0 || (len(adjs) > 0 && adjs[len(adjs)-1].ReadingAfter == 0) {
		msg := fmt.Sprintf("Play “%s”, then press Read.", p.File)
		if len(rs) > 0 {
			msg = "Keep the same pattern playing and press Read to check your change."
		}
		return Step{Kind: "read", Phase: phase, Cycle: cycle, Patch: &p, Title: title, Message: msg}, false
	}

	last := rs[len(rs)-1]
	learn(s, phase, cycle)
	sug := suggest(s, phase, last.Eval)
	if reason := stopReason(s, rs, sug); reason != "" {
		s.Stops[fmt.Sprintf("%s/%d", phase, cycle)] = reason
		finishPhase(s, last.Eval.DE)
		return Step{}, true
	}
	ev := last.Eval
	return Step{
		Kind: "adjust", Phase: phase, Cycle: cycle, Patch: &p, Title: title,
		Message: fmt.Sprintf("Open the TV's white balance menu (2-point) and make this change, then enter the new value. %s",
			StatusLine(ev, s.Setup.PassDE)),
		Suggestion: &sug, Eval: &ev, Pass: ev.DE < s.Setup.PassDE,
	}, false
}

// StatusLine is a one-line plain summary of a gray reading.
func StatusLine(e session.Eval, pass float64) string {
	verdict := "Within target."
	if e.DE >= pass {
		verdict = "Not there yet."
	}
	return fmt.Sprintf("Error %.1f (target under %.1f). %s", e.DE, pass, verdict)
}

func finishPhase(s *session.Session, de float64) {
	switch s.Phase {
	case PhaseGain:
		if s.Cycle > 1 && len(s.PhaseAdjustments(PhaseGain, s.Cycle)) == 0 {
			// Gain still held after the Offset round: the loop is done.
			offerFine(s)
			return
		}
		s.Phase = PhaseOffset
	case PhaseOffset:
		gain := s.LastReading(PhaseGain, s.Cycle)
		sum := session.CycleSummary{Cycle: s.Cycle, OffsetDE: de, Controls: s.CopyControls()}
		if gain != nil {
			sum.GainDE = gain.Eval.DE
		}
		s.Cycles = append(s.Cycles, sum)
		if s.Cycle >= MaxCycles {
			s.Stops[fmt.Sprintf("loop/%d", s.Cycle)] = StopTradeoff
			s.Notes = append(s.Notes, tradeoffNote(s))
			// The TV is on the last round's values; the sweep should measure
			// the best round's, so have the user set those first.
			s.Phase = PhaseBest
			return
		}
		s.Cycle++
		s.Phase = PhaseGain
	}
}

// bestCycle is the round with the lowest combined Gain and Offset error.
func bestCycle(s *session.Session) session.CycleSummary {
	best := s.Cycles[0]
	for _, c := range s.Cycles[1:] {
		if c.GainDE+c.OffsetDE < best.GainDE+best.OffsetDE {
			best = c
		}
	}
	return best
}

// bestStep asks for one control at a time until the TV matches the best
// round, then moves on to the final sweep.
func bestStep(s *session.Session) (Step, bool) {
	if len(s.Cycles) == 0 {
		offerFine(s)
		return Step{}, true
	}
	best := bestCycle(s)
	for _, k := range session.WhiteBalanceControls {
		from, to := s.Controls[k], best.Controls[k]
		if from == to {
			continue
		}
		verb := "Raise"
		if to < from {
			verb = "Lower"
		}
		sug := Suggestion{
			Control: k, From: from, To: to, Delta: to - from,
			Why:  fmt.Sprintf("Round %d had the lowest overall error, so the final sweep should measure its values.", best.Cycle),
			Text: fmt.Sprintf("%s %s by %s (from %s to %s).", verb, k, fmtNum(math.Abs(to-from)), fmtNum(from), fmtNum(to)),
		}
		return Step{
			Kind: "adjust", Phase: PhaseBest, Cycle: s.Cycle,
			Title:      "Set the best values",
			Message:    "Gain and Offset kept trading error, so go back to the best round's values. Make this change in the TV's white balance menu, then enter the new value.",
			Suggestion: &sug,
		}, false
	}
	offerFine(s)
	return Step{}, true
}

func tradeoffNote(s *session.Session) string {
	best := bestCycle(s)
	var parts []string
	for _, k := range session.WhiteBalanceControls {
		parts = append(parts, fmt.Sprintf("%s %s", k, fmtNum(best.Controls[k])))
	}
	return fmt.Sprintf("%s Best overall set was round %d: %s.", StopMessage(StopTradeoff), best.Cycle, strings.Join(parts, ", "))
}

// stopReason applies the stop rule to the readings of one phase and round.
func stopReason(s *session.Session, rs []session.Reading, sug Suggestion) string {
	n := len(rs)
	de := rs[n-1].Eval.DE
	goal := Goal(s)
	if de < goal {
		return StopPass
	}
	// The error left is about what the meter can tell apart.
	if s.Noise > 0 && de <= s.Noise && de < s.Setup.PassDE {
		return StopNoise
	}
	if sug.Delta == 0 {
		return StopOvershoot
	}
	if n >= 3 {
		d1 := rs[n-2].Eval.DE - de
		d2 := rs[n-3].Eval.DE - rs[n-2].Eval.DE
		if s.Noise > 0 && math.Abs(d1) < s.Noise && math.Abs(d2) < s.Noise && de < s.Setup.PassDE {
			return StopNoise
		}
		// Flat progress ends Quick; Thorough keeps going toward its goal.
		if s.Setup.Level != session.Thorough && rs[n-3].Eval.DE-de < MinGain && de < s.Setup.PassDE {
			return StopFlat
		}
	}
	if len(s.PhaseAdjustments(s.Phase, s.Cycle)) >= MaxAdjustments {
		return StopLimit
	}
	return ""
}

func channelName(i int) string { return [3]string{"Red", "Green", "Blue"}[i] }

// suggest picks the channel furthest from 100 % and the number of clicks to
// move it, using the learned sensitivity. Delta is 0 when even one click
// would overshoot.
func suggest(s *session.Session, phase string, e session.Eval) Suggestion {
	dev := [3]float64{e.Balance.R - 100, e.Balance.G - 100, e.Balance.B - 100}
	ch := 0
	for i := 1; i < 3; i++ {
		if math.Abs(dev[i]) > math.Abs(dev[ch]) {
			ch = i
		}
	}
	kind := "Gain"
	if phase == PhaseOffset {
		kind = "Offset"
	}
	control := channelName(ch) + " " + kind
	if level, ok := phaseLevel(phase); ok {
		control = session.FineControls(level)[ch]
	}
	sens := Sensitivity(s, control)
	clicks := math.Round(math.Abs(dev[ch]) / sens)
	// One click moves the channel by sens; if that's more than twice what's
	// left, the press lands further away on the other side.
	if clicks == 0 || sens > 2*math.Abs(dev[ch]) {
		return Suggestion{Control: control, Why: fmt.Sprintf("%s is %+.1f%%, less than one click.", channelName(ch), dev[ch])}
	}
	delta := -math.Copysign(clicks, dev[ch])
	from := s.Controls[control]
	verb := "Raise"
	if delta < 0 {
		verb = "Lower"
	}
	why := describeTint(e.Balance, phase)
	return Suggestion{
		Control: control, From: from, To: from + delta, Delta: delta, Why: why,
		Text: fmt.Sprintf("%s %s by %s (from %s to %s).", verb, control, fmtNum(math.Abs(delta)), fmtNum(from), fmtNum(from+delta)),
	}
}

func describeTint(b colorsci.Balance, phase string) string {
	where := "Whites"
	if phase == PhaseOffset {
		where = "Dark grays"
	}
	if level, ok := phaseLevel(phase); ok {
		where = fmtNum(level) + "% grays"
	}
	type c struct {
		name string
		v    float64
	}
	hi := c{"red", b.R}
	lo := c{"red", b.R}
	for _, x := range []c{{"green", b.G}, {"blue", b.B}} {
		if x.v > hi.v {
			hi = x
		}
		if x.v < lo.v {
			lo = x
		}
	}
	tint := map[string]string{"red": "reddish", "green": "greenish", "blue": "bluish"}[hi.name]
	if math.Abs(lo.v-100) > math.Abs(hi.v-100) {
		tint = map[string]string{"red": "short of red (cyan tint)", "green": "short of green (magenta tint)", "blue": "short of blue (yellow tint)"}[lo.name]
	}
	return fmt.Sprintf("%s are %s: red %.1f%%, green %.1f%%, blue %.1f%%.", where, tint, b.R, b.G, b.B)
}

// Sensitivity is the learned percent change of a channel per click.
func Sensitivity(s *session.Session, control string) float64 {
	if v, ok := s.Sensitivity[sensKey(control)]; ok && v > 0 {
		return v
	}
	if strings.HasSuffix(control, "Offset") {
		return DefaultOffSens
	}
	return DefaultGainSens
}

// learn updates sensitivities from this phase's adjustments that have a
// reading before and after. Several changes logged before one reading are
// learned from together only if they are all to the same control (say, a typo
// corrected); changes to different controls can't be told apart, so they are
// skipped.
func learn(s *session.Session, phase string, cycle int) {
	for _, ch := range newChanges(s, phase, cycle) {
		i := channelIndex(ch.control)
		if i < 0 {
			continue
		}
		b, a := ch.before.Eval.Balance, ch.after.Eval.Balance
		obs := math.Abs([3]float64{a.R - b.R, a.G - b.G, a.B - b.B}[i]) / math.Abs(ch.clicks)
		if obs > 0.05 && obs < 20 {
			old := Sensitivity(s, ch.control)
			s.Sensitivity[sensKey(ch.control)] = 0.5*old + 0.5*obs
		}
	}
}

// change is one control moved between two readings.
type change struct {
	control       string
	clicks        float64
	before, after *session.Reading
}

// newChanges returns the phase's changes that haven't been learned from yet,
// and marks them as learned.
func newChanges(s *session.Session, phase string, cycle int) []change {
	if s.Learned == nil {
		s.Learned = map[int]bool{}
	}
	var out []change
	adjs := s.PhaseAdjustments(phase, cycle)
	for i := 0; i < len(adjs); {
		// Group the adjustments that share the same reading after.
		j := i + 1
		for j < len(adjs) && adjs[j].ReadingAfter == adjs[i].ReadingAfter {
			j++
		}
		group := adjs[i:j]
		i = j
		first, last := group[0], group[len(group)-1]
		if first.ReadingAfter == 0 || s.Learned[last.ID] {
			continue
		}
		same := true
		for _, a := range group {
			s.Learned[a.ID] = true
			same = same && a.Control == first.Control
		}
		rb, ra := s.Reading(first.ReadingBefore), s.Reading(last.ReadingAfter)
		clicks := last.After - first.Before
		if !same || rb == nil || ra == nil || clicks == 0 {
			continue
		}
		out = append(out, change{first.Control, clicks, rb, ra})
	}
	return out
}

func channelIndex(control string) int {
	c := strings.ToLower(control)
	switch {
	case strings.HasPrefix(c, "red"):
		return 0
	case strings.HasPrefix(c, "green"):
		return 1
	case strings.HasPrefix(c, "blue"):
		return 2
	}
	return -1
}

func fmtNum(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}
