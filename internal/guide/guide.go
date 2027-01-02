// Package guide is the step-by-step grayscale guidance: it decides what the
// user does next (play a file, read, change a TV control), suggests which
// control to move and by how much, and decides when to stop.
//
// The flow for 2-point white balance:
//
//	prep:*  (optional) the guided setup, one TV setting at a time, see prep.go
//	before  (optional) read every gray step, for the before/after report
//	white   (if there was no before sweep) read 100 % once, for the
//	        reference white that delta E is scored against
//	contrast    (optional) check that the brightest steps aren't clipped
//	gamma       (optional, SDR) try other Gamma choices if the middle grays
//	            are off, see gamma.go
//	brightness  (optional) set Brightness on the 10 % patch, see levels.go
//	peak    after such a change, read white again
//	noise   read the Gain patch three times to learn the meter's noise
//	gain    adjust Gain on a bright patch until the stop rule ends it
//	offset  adjust Offset on a dark patch until the stop rule ends it
//	        then back to gain for another round if Gain no longer passes
//	        (at most MaxCycles rounds, because Gain and Offset interact)
//	best    if the rounds ran out, set the controls back to the best round
//	fine?  ask whether to fine-tune each gray step
//	map*   (optional) find which gray each of those controls changes, see finder.go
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
	quickShare      = 0.7
	minGainLevel    = 50.0 // percent, the darkest patch Gain is adjusted on
	gainHeadroom    = 0.7  // the Gain patch asks for at most this share of the TV's peak
	maxDrift        = 1.0  // percent over NoiseReads readings before the TV counts as settled
	maxNoiseReads   = 2 * NoiseReads
	ThoroughGoal    = 1.0
	DefaultGainSens = 1.0 // percent of the channel's light per click, before any are learned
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
	StopDark      = "dark"
	StopNotGamma  = "notgamma"
	StopFar       = "far"
	StopPrep      = "prep"
	StopDead      = "dead"
	StopPeak      = "peak"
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
	case StopDark:
		return "Left as it is: this gray is too dark for the meter to judge its color."
	case StopDead:
		return "Left as it is: this step's controls did nothing."
	case StopPeak:
		return "Left as it is: the TV is at its brightest here, where these controls do nothing."
	case StopPrep:
		return "Chosen in the guided setup."
	case StopNotGamma:
		return "Left as it is: the grays aren't off in the way Gamma would change them."
	case StopFar:
		return fmt.Sprintf("Stopped %.0f from where it started. Needing more than that usually means another setting is the cause, such as Gamma, and it can hide detail in dark scenes.", maxBrightTotal)
	case StopLimit:
		return "Stopped after many adjustments."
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
	Text    string  `json:"text"`             // "Lower Blue Gain by 2 (from 0 to -2)."
	Choice  string  `json:"choice,omitempty"` // for settings picked by name; "" leaves the pick to the user
}

// Step is what the UI shows next.
type Step struct {
	Kind       string          `json:"kind"` // read, video (only from one), adjust, pick (a setting by name), enter, choose, prep, done
	Phase      string          `json:"phase"`
	Cycle      int             `json:"cycle"`
	Patch      *patterns.Patch `json:"patch,omitempty"`
	Title      string          `json:"title"`
	Message    string          `json:"message"`
	Find       string          `json:"find,omitempty"`       // where the change is made, for a TV without menu directions
	Suggestion *Suggestion     `json:"suggestion,omitempty"` // the first of Changes
	Changes    []Suggestion    `json:"changes,omitempty"`    // everything to change before the next reading
	Eval       *session.Eval   `json:"eval,omitempty"`
	Pass       bool            `json:"pass"`
	Progress   string          `json:"progress,omitempty"`  // "3 of 11"
	Controls   []string        `json:"controls,omitempty"`  // the controls that can be changed in this step
	Where      *Where          `json:"where,omitempty"`     // menu directions, for TVs with a profile
	Prep       *Prep           `json:"prep,omitempty"`      // guided setup only
	Video      *Video          `json:"video,omitempty"`     // one file with all the patterns this step needs
	ReadsNext  bool            `json:"readsNext,omitempty"` // see ReadsNext; only set for the UI
	AtEnd      bool            `json:"atEnd,omitempty"`     // the change is to where the control stops
	MayVideo   bool            `json:"mayVideo,omitempty"`  // this could be read from one video, but isn't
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
	// A black as light as white is a mistake, such as a covered meter, and has no curve.
	black := math.Max(measuredY(s, 0), 0)
	if black >= white {
		black = 0
	}
	switch s.Setup.SDRGamma {
	case "", "bt1886":
		return colorsci.BT1886(p.Signal, white, black)
	}
	if g, err := strconv.ParseFloat(s.Setup.SDRGamma, 64); err == nil && g >= minGamma && g <= maxGamma {
		return colorsci.PowerGamma(p.Signal, g, white, black)
	}
	return colorsci.BT1886(p.Signal, white, black)
}

// measuredY returns the newest reading's luminance at a level (sweep, before
// and white phases), or 0.
func measuredY(s *session.Session, level float64) float64 {
	for i := len(s.Readings) - 1; i >= 0; i-- {
		r := s.Readings[i]
		if r.Color == "" && math.Abs(r.Level-level) < 0.01 && isReference(r.Phase) {
			return r.XYZ.Y
		}
	}
	return 0
}

// isReference reports whether a phase's white and black readings are what
// other readings are scored against.
func isReference(phase string) bool {
	switch phase {
	case PhaseBefore, PhaseWhite, PhaseContrast, PhaseGamma, PhasePeak, PhaseSweep:
		return true
	}
	return strings.HasPrefix(phase, finePrefix) || IsPrep(phase)
}

// Goal is the delta E the loop aims for. Quick goes a little under the pass
// threshold, because the steps next to the adjusted patch are usually worse
// and a reading at 2.9 can come out over 3 the next time.
func Goal(s *session.Session) float64 {
	if s.Setup.Level == session.Thorough {
		return math.Min(ThoroughGoal, s.Setup.PassDE)
	}
	return quickShare * s.Setup.PassDE
}

// Begin moves a new session to its first phase.
func Begin(s *session.Session) {
	if s.Setup.Guided {
		beginPrep(s)
		return
	}
	beginMeasuring(s)
}

func beginMeasuring(s *session.Session) {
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
		st, atEnd := endStep(s)
		advanced := false
		if !atEnd {
			st, advanced = next(s)
		}
		if !advanced {
			if len(st.Changes) > 0 {
				st.Suggestion = &st.Changes[0]
			}
			st.Where = where(s, st)
			if st.Kind == "read" && s.Redoing == st.Phase {
				st.Message = redoMessage(s, st.Patch)
			}
			reword(s, &st)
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
	if IsPrep(s.Phase) {
		return prepStep(s)
	}
	if isFinder(s.Phase) {
		return finderStep(s)
	}
	switch s.Phase {
	case PhaseTouchAsk:
		return touchAskStep(s)
	case "":
		Begin(s)
		return Step{}, true
	case PhaseBefore, PhaseSweep:
		return sweepStep(s)
	case PhaseWhite:
		return whiteStep(s)
	case PhaseBrightness:
		return brightnessStep(s)
	case PhaseContrast:
		return contrastStep(s)
	case PhaseGamma:
		return gammaStep(s)
	case PhasePeak:
		return peakStep(s)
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

// sweepPlan is the order a sweep reads in: white first, because everything
// else is scored against it, then from black up.
func sweepPlan(s *session.Session) []patterns.Patch {
	grays := s.Plan()
	n := len(grays) - 1
	plan := append([]patterns.Patch{grays[n]}, grays[:n]...)
	return append(plan, s.ColorPlan()...)
}

// Rescore scores a sweep's readings again after its white or black was read
// (again), so the log agrees with the report.
func Rescore(s *session.Session, r session.Reading) {
	if r.Color != "" || (r.Level != 100 && r.Level != 0) || (r.Phase != PhaseBefore && r.Phase != PhaseSweep) {
		return
	}
	for i := range s.Readings {
		x := &s.Readings[i]
		if x.Phase == r.Phase && x.Color == "" && (x.Phase != PhaseSweep || x.ID > s.SweepFrom) {
			x.Eval = Evaluate(s, s.Patch(x.Level), x.XYZ)
		}
	}
}

func sweepStep(s *session.Session) (Step, bool) {
	plan := sweepPlan(s)
	type key struct {
		level float64
		color string
	}
	done := map[key]bool{}
	again := s.Phase == PhaseSweep && s.TouchUp != nil && s.TouchUp.From > s.SweepFrom // only the colors
	for _, r := range s.Readings {
		if again && r.ID <= s.TouchUp.From && r.Color != "" && r.Color != patterns.ColorWhite {
			continue
		}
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
		if again {
			n := len(patterns.ColorNames)
			return Step{Kind: "read", Phase: s.Phase, Cycle: s.Cycle, Patch: &p, Title: "Measure the colors again",
				Message: "Wait for the picture to settle, then press Read.", Progress: fmt.Sprintf("%d of %d", i+1-(len(plan)-n), n)}, false
		}
		if s.Phase == PhaseSweep {
			title = "Measure everything again"
		}
		step := Step{
			Kind: "read", Phase: s.Phase, Cycle: s.Cycle, Patch: &p, Title: title,
			Message:  sweepMessage(p, i) + missedMessage(s),
			Progress: fmt.Sprintf("%d of %d", i+1, len(plan)),
		}
		if len(done) == 0 && s.Redoing == "" && !s.Setup.Monitor {
			sweepVideo(s, &step)
		}
		return step, false
	}
	if s.Phase == PhaseBefore {
		toLevels(s)
	} else if !offerTouchUp(s) {
		s.Phase = PhaseDone
	}
	return Step{}, true
}

func sweepMessage(p patterns.Patch, i int) string {
	msg := "Wait for the picture to settle, then press Read."
	switch i {
	case 0:
		msg += " White comes first, because the other steps are scored against it."
	case 1:
		msg += " From here the files go in order."
	}
	return msg
}

func whiteStep(s *session.Session) (Step, bool) {
	if len(s.PhaseReadings(PhaseWhite, s.Cycle)) > 0 {
		toLevels(s)
		return Step{}, true
	}
	p := s.Patch(100)
	return Step{
		Kind: "read", Phase: PhaseWhite, Cycle: s.Cycle, Patch: &p, Title: "Measure white",
		Message: readFile + " Errors are scored against your TV's own white, so the app needs it first.",
	}, false
}

// chooseGainLevel picks the patch for Gain. Above its peak an HDR TV rolls
// off, and a channel that has run out of light there can't be raised, so the
// patch has to be well below the peak.
func chooseGainLevel(s *session.Session) float64 {
	level := s.Setup.GainLevel
	peak := measuredY(s, 100)
	if s.Setup.Format != patterns.HDR10 || peak <= 0 {
		return level
	}
	pick := s.Patch(level).Level
	for _, p := range s.Plan() {
		if p.Level < minGainLevel || p.Level > level {
			continue
		}
		if p.Level == minGainLevel || colorsci.PQToNits(p.Signal) <= gainHeadroom*peak {
			pick = p.Level
		}
	}
	return pick
}

// gainPatch is the patch Gain is adjusted on.
func gainPatch(s *session.Session) patterns.Patch {
	if s.GainLevel > 0 {
		return s.Patch(s.GainLevel)
	}
	return s.Patch(s.Setup.GainLevel) // sessions from before it was chosen
}

// toNoise starts the white balance.
func toNoise(s *session.Session) {
	s.GainLevel = chooseGainLevel(s)
	s.Phase, s.Cycle = PhaseNoise, 1
}

// drift is how much the last readings of a steady patch moved in one
// direction, in percent; 0 if they went up and down.
func drift(rs []session.Reading) float64 {
	first, last := rs[0].XYZ.Y, rs[len(rs)-1].XYZ.Y
	if first <= 0 {
		return 0
	}
	for i := 1; i < len(rs); i++ {
		if (rs[i].XYZ.Y-rs[i-1].XYZ.Y)*(last-first) <= 0 {
			return 0
		}
	}
	return (last - first) / first * 100
}

func noiseStep(s *session.Session) (Step, bool) {
	rs := s.PhaseReadings(PhaseNoise, 1)
	p := gainPatch(s)
	step := Step{Kind: "read", Phase: PhaseNoise, Cycle: 1, Patch: &p, Title: "Check how steady the readings are"}
	if n := len(rs); n < NoiseReads {
		step.Message = fmt.Sprintf("Keep the meter still: it will read %d times to learn how steady it is (reading %d of %d).",
			NoiseReads, n+1, NoiseReads)
		step.Progress = fmt.Sprintf("%d of %d", n+1, NoiseReads)
		return step, false
	}
	rs2 := rs[len(rs)-NoiseReads:]
	d := drift(rs2)
	if math.Abs(d) > maxDrift {
		if len(rs) < maxNoiseReads {
			step.Title = "Let the TV settle"
			step.Message = fmt.Sprintf("The TV's brightness is still drifting: it moved %+.1f%% over the last %d readings. If it has been on for less than 30 minutes, let it warm up first. Then press Read, with the same pattern playing.", d, NoiseReads)
			step.Progress = fmt.Sprintf("%d of up to %d", len(rs)+1, maxNoiseReads)
			return step, false
		}
		s.Notes = append(s.Notes, fmt.Sprintf("The TV's brightness was still drifting when the adjustments started (%+.1f%% over %d readings), so small differences may not be real. A longer warm-up helps.", d, NoiseReads))
	}
	lo, hi := math.Inf(1), math.Inf(-1)
	for _, r := range rs2 {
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
	p, kind, controls := gainPatch(s), "Gain", s.Setup.GainControls()
	if phase == PhaseOffset {
		p, kind, controls = s.Patch(s.Setup.OffsetLevel), "Offset", session.WhiteBalanceControls[3:]
	}
	rs := s.PhaseReadings(phase, cycle)
	adjs := s.PhaseAdjustments(phase, cycle)
	step := Step{Phase: phase, Cycle: cycle, Patch: &p, Title: fmt.Sprintf("Adjust %s (round %d)", kind, cycle), Controls: controls}

	if s.Stops[stopKey(s)] != "" {
		if step.Changes = restore(s, p.Name, controls, rs); len(step.Changes) > 0 {
			step.Kind = "adjust"
			step.Title = "Set the best " + kind + " values"
			step.Message = "The last changes didn't help, so go back to the values that measured best."
			return step, false
		}
		de := rs[len(rs)-1].Eval.DE
		if len(adjs) > 0 && adjs[len(adjs)-1].ReadingAfter == 0 {
			de = best(rs).Eval.DE // those values were just set again
		}
		finishPhase(s, de)
		return Step{}, true
	}

	// Need a fresh reading: none yet, or the last change hasn't been read.
	if len(rs) == 0 || (len(adjs) > 0 && adjs[len(adjs)-1].ReadingAfter == 0) {
		step.Kind = "read"
		step.Message = readFile
		if len(rs) > 0 {
			step.Message = "Keep the same pattern playing and press Read to check your change."
		}
		return step, false
	}

	learn(s, phase, cycle)
	ev := rs[len(rs)-1].Eval
	changes, reason := advise(s, controls, rs, len(adjs), Goal(s))
	if reason != "" && len(changes) == 0 { // putting a control back is checked first
		s.Stops[stopKey(s)] = reason
		return Step{}, true
	}
	step.Kind, step.Changes, step.Eval, step.Pass = "adjust", changes, &ev, ev.DE < s.Setup.PassDE
	step.Find = "Open the TV's 2-point white balance menu."
	step.Message = StatusLine(ev, s.Setup.PassDE)
	return step, false
}

// readFile is for a step that reads the file the UI names in its heading.
const readFile = "Press Read when the file is playing."

// StatusLine is a one-line plain summary of a gray reading.
func StatusLine(e session.Eval, pass float64) string {
	if e.DE >= pass {
		return fmt.Sprintf("Error %.1f. Aim for under %.1f.", e.DE, pass)
	}
	return fmt.Sprintf("Error %.1f, already under %.1f. This should bring it closer.", e.DE, pass)
}

func finishPhase(s *session.Session, de float64) {
	switch s.Phase {
	case PhaseGain:
		if s.Setup.Monitor { // no Offset to go back and forth with
			offerFine(s)
			return
		}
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

// bestStep asks for the best round's values, then moves on.
func bestStep(s *session.Session) (Step, bool) {
	if len(s.Cycles) == 0 {
		offerFine(s)
		return Step{}, true
	}
	best := bestCycle(s)
	why := fmt.Sprintf("Round %d had the lowest overall error, so its values are the ones to measure at the end.", best.Cycle)
	var changes []Suggestion
	for _, k := range session.WhiteBalanceControls {
		if from, to := s.Controls[k], best.Controls[k]; from != to {
			changes = append(changes, newSuggestion(k, from, to, why))
		}
	}
	if len(changes) > 0 {
		return Step{
			Kind: "adjust", Phase: PhaseBest, Cycle: s.Cycle,
			Title:   "Set the best values",
			Message: "Gain and Offset kept undoing each other, so go back to the best round's values in the TV's white balance menu.",
			Changes: changes, Controls: session.WhiteBalanceControls,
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

func channelName(i int) string { return [3]string{"Red", "Green", "Blue"}[i] }

func fmtNum(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}
