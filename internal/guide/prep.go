package guide

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/danvanton/easy-calibrate/internal/colorsci"
	"github.com/danvanton/easy-calibrate/internal/patterns"
	"github.com/danvanton/easy-calibrate/internal/session"
)

// The guided setup, before anything is measured for the record: picture mode,
// light sensor and the like, Backlight, Color Temperature and Gamma, one thing
// per screen. It is part of the session, so every reading is saved and a
// closed app carries on where it was.
//
// What the viewer likes is taken as given: how bright white is, and how light
// the middle grays are. The latter sets the SDR target, because the name in a
// TV's Gamma menu doesn't always say what the TV does.

const prepPrefix = "prep:"

const (
	prepMode       = prepPrefix + "mode"
	prepSensor     = prepPrefix + "sensor"
	prepEnergy     = prepPrefix + "energy"
	prepDimming    = prepPrefix + "dimming"
	prepPresetName = prepPrefix + "presetname"
	prepBacklight  = prepPrefix + "backlight"
	prepPreset     = prepPrefix + "preset"
	prepCheck      = prepPrefix + "check"
	prepGammaName  = prepPrefix + "gammaname"
	prepLook       = prepPrefix + "look"
	prepGamma      = prepPrefix + "gamma"
	prepCurve      = prepPrefix + "curve"
	prepLevels     = prepPrefix + "levels"
	prepWB         = prepPrefix + "wb"
	prepReady      = prepPrefix + "ready"
	prepChanged    = prepPrefix + "changed" // not a screen: marks that the picture mode had changed
)

// The order is free, except for the second picture mode check: it goes where the file
// changes for the first time, which is when a TV may switch modes.
var (
	prepSDR = []string{prepMode, prepSensor, prepEnergy, prepDimming, prepPresetName, prepBacklight, prepPreset,
		prepCheck, prepGammaName, prepLook, prepGamma, prepLevels, prepWB, prepReady}
	prepHDR = []string{prepMode, prepSensor, prepEnergy, prepDimming, prepPresetName, prepBacklight,
		prepCheck, prepPreset, prepCurve, prepLevels, prepWB, prepReady}
)

// prepSetting is the setting each screen is about, by its name in the TV
// profiles.
var prepSetting = map[string]string{
	prepMode: "Picture mode", prepCheck: "Picture mode", prepSensor: "Light sensor", prepEnergy: "Energy saving",
	prepDimming: "Local dimming", prepPresetName: session.Preset, prepPreset: session.Preset, prepBacklight: "Backlight",
	prepGammaName: session.Gamma, prepGamma: session.Gamma, prepCurve: session.Gamma, prepLevels: "Brightness and Contrast",
}

// How a screen ended, kept with the stop reasons.
const (
	prepDone    = "done"
	prepSkipped = "skipped"
	prepAuto    = "auto" // never shown, so Back passes it
	prepUse     = "use:" // before the name of the choice to keep, until it is set and read
)

const (
	maxLookName = 0.15  // between the gamma a menu name promises and the measured one
	lookSnap    = 0.101 // a look this close to a standard gamma is calibrated to that
	minGamma    = 1.6   // outside these a reading is a mistake
	maxGamma    = 3.0
	standardSDR = "bt1886" // about 2.4 on a TV with good blacks
)

// Prep is what the UI needs for a guided setup screen.
type Prep struct {
	Setting  string       `json:"setting,omitempty"`
	Label    string       `json:"label,omitempty"` // of the text field; none if empty
	Value    string       `json:"value,omitempty"`
	Numbers  []string     `json:"numbers,omitempty"` // controls to enter as numbers
	Options  []string     `json:"options,omitempty"` // known names to pick from
	Tries    []PrepTry    `json:"tries,omitempty"`
	Facts    []PrepFact   `json:"facts,omitempty"`
	Actions  []PrepAction `json:"actions,omitempty"`
	Back     bool         `json:"back"`
	Readings int          `json:"readings"` // so the UI knows when a field is for a new question
}

// PrepTry is one choice of a setting and what it measured.
type PrepTry struct {
	Name   string `json:"name"`
	Result string `json:"result"`
	Error  string `json:"error"`
	Best   bool   `json:"best"`
}

// PrepFact is one line of the summary.
type PrepFact struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// PrepAction is a button.
type PrepAction struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Hint    string `json:"hint,omitempty"`
	Primary bool   `json:"primary,omitempty"`
}

// PrepAnswer is what the user did on a screen.
type PrepAnswer struct {
	Phase  string             `json:"phase"`
	Action string             `json:"action"` // one of the screen's, or "back" or "leave"
	Value  string             `json:"value"`
	Values map[string]float64 `json:"values"`
}

// IsPrep reports whether a phase belongs to the guided setup.
func IsPrep(phase string) bool { return strings.HasPrefix(phase, prepPrefix) }

func prepKey(phase string) string { return phase + "/1" }

func prepPlan(s *session.Session) []string {
	if s.Setup.Format == patterns.HDR10 {
		return prepHDR
	}
	return prepSDR
}

func beginPrep(s *session.Session) { s.Phase, s.Cycle = prepMode, 1 }

// leavePrep starts the calibration with the settings as they are now.
func leavePrep(s *session.Session) {
	s.Begin()
	beginMeasuring(s)
}

// endPrep finishes the current screen and goes to the next one.
func endPrep(s *session.Session, how string) {
	s.Stops[prepKey(s.Phase)] = how
	plan := prepPlan(s)
	for _, p := range plan[slices.Index(plan, s.Phase)+1:] {
		if s.Stops[prepKey(p)] == "" {
			s.Phase = p
			return
		}
	}
	leavePrep(s)
}

// prepPrevious is the screen Back goes to, or "".
func prepPrevious(s *session.Session) string {
	plan := prepPlan(s)
	for i := slices.Index(plan, s.Phase) - 1; i >= 0; i-- {
		if s.Stops[prepKey(plan[i])] != prepAuto {
			return plan[i]
		}
	}
	return ""
}

// PrepChoice is the choice a reading of a phase is taken with.
func PrepChoice(s *session.Session, phase string) string {
	switch phase {
	case prepBacklight, prepPreset:
		return s.Choice(session.Preset)
	case prepLook, prepGamma:
		return s.Choice(session.Gamma)
	}
	return ""
}

// prepReadings lists the readings of a level from some screens that still
// count, oldest first.
func prepReadings(s *session.Session, level float64, since int, phases ...string) (out []session.Reading) {
	for _, r := range s.Readings {
		if r.ID > s.PrepFrom && r.ID > since && r.Level == level && r.Color == "" && slices.Contains(phases, r.Phase) {
			out = append(out, r)
		}
	}
	return out
}

func newest(rs []session.Reading) *session.Reading {
	if len(rs) == 0 {
		return nil
	}
	return &rs[len(rs)-1]
}

// prepWhite is the newest white reading, which the grays are compared with.
func prepWhite(s *session.Session) *session.Reading {
	return newest(prepReadings(s, 100, 0, prepBacklight, prepPreset))
}

func middleReadings(s *session.Session) []session.Reading {
	w := prepWhite(s)
	if w == nil {
		return nil
	}
	return prepReadings(s, gammaLevel, w.ID, prepLook, prepGamma)
}

// presetPatch is what Color Temperature is compared on: white, or for HDR a
// bright gray, because at its peak a TV can run out of one color.
func presetPatch(s *session.Session) patterns.Patch {
	if s.Setup.Format == patterns.HDR10 {
		return s.Patch(chooseGainLevel(s))
	}
	return s.Patch(100)
}

func presetReadings(s *session.Session) []session.Reading {
	w := newest(prepReadings(s, 100, 0, prepBacklight))
	if w == nil {
		return nil
	}
	return prepReadings(s, presetPatch(s).Level, w.ID-1, prepBacklight, prepPreset)
}

// prepPatch is the file that should be playing on a screen.
func prepPatch(s *session.Session) *patterns.Patch {
	p := s.Patch(100)
	switch plan := prepPlan(s); {
	case s.Phase == prepReady:
		return nil
	case slices.Index(plan, s.Phase) < slices.Index(plan, prepCheck):
	case s.Setup.Format == patterns.HDR10:
		p = presetPatch(s)
	default:
		p = s.Patch(gammaLevel)
	}
	return &p
}

func prepStep(s *session.Session) (Step, bool) {
	plan := prepPlan(s)
	// A phase from another version of the app.
	if slices.Index(plan, s.Phase) < 0 {
		s.Phase = prepMode
	}
	// There is nothing to compare for a setting the TV doesn't have.
	if s.Phase == prepPreset && s.Stops[prepKey(prepPresetName)] == prepSkipped ||
		s.Phase == prepGamma && s.Stops[prepKey(prepGammaName)] == prepSkipped {
		endPrep(s, prepAuto)
		return Step{}, true
	}
	set := prepSetting[s.Phase]
	pr := &Prep{Setting: set, Back: prepPrevious(s) != "", Readings: len(s.Readings)}
	st := Step{Kind: "prep", Phase: s.Phase, Cycle: 1, Patch: prepPatch(s), Prep: pr,
		Progress: fmt.Sprintf("Setup %d of %d", slices.Index(plan, s.Phase)+1, len(plan))}
	next := PrepAction{ID: "next", Label: "Next", Primary: true}
	none := PrepAction{ID: "none", Label: "My TV doesn't have this"}
	note := func(title, message, label, button string) {
		next.Label = button
		st.Title, st.Message, pr.Label, pr.Value = title, message, label, s.Choice(set)
		pr.Actions = []PrepAction{next, none}
	}
	hdr := s.Setup.Format == patterns.HDR10
	mode := s.Setup.PictureMode

	switch s.Phase {
	case prepMode:
		st.Title = "Pick the picture mode"
		st.Message = fmt.Sprintf("Play “%s”. While it is playing, open the TV's menu and pick the picture mode you want to calibrate.", st.Patch.File)
		if hdr {
			st.Message += " TVs keep separate settings for HDR, so what the menu says at other times doesn't count."
		} else {
			st.Message += " TVs keep separate settings for SDR and HDR, so what the menu says at other times doesn't count."
		}
		if s.Stops[prepKey(prepChanged)] != "" {
			st.Title = "Pick the picture mode again"
			st.Message = fmt.Sprintf("The settings entered so far may belong to the other mode, so let's go through them again. Your answers are kept, so this is quick. Play “%s”, then pick the mode you want while it is playing.", st.Patch.File)
		}
		pr.Label, pr.Value, pr.Actions = "Picture mode now says", mode, []PrepAction{next}
	case prepSensor:
		note("Turn off the light sensor", "It changes the picture when the room gets lighter or darker, which would spoil the readings. Keep the same file playing.", "Light sensor now says", "It's off")
		pr.Value = "Off"
	case prepEnergy:
		note("Turn off energy saving", "It dims the picture by itself, which would spoil the readings.", "Energy saving now says", "It's off")
		pr.Value = "Off"
	case prepDimming:
		note("Look up Local dimming", "Leave it the way you watch. The app only notes it, because changing it later would change the readings.", "Local dimming says", "Next")
	case prepPresetName:
		note("Look up Color Temperature", "Don't change it yet. The app first measures it as it is.", "Color Temperature says", "Next")
	case prepCurve:
		note("Check the HDR Gamma setting", "HDR has a fixed curve, so there is nothing to compare here. If the TV has a Gamma setting, pick ST.2084, which is also called PQ.", "Gamma now says", "Next")
	case prepGammaName:
		note("Look up Gamma", "It decides how light the grays between black and white are. Don't change it. The app measures what it does, since the name doesn't always tell.", "Gamma says", "Next")

	case prepBacklight:
		w := newest(prepReadings(s, 100, 0, prepBacklight))
		if w == nil {
			return prepRead(st, "Measure how bright white is", "Put the meter on the pattern and close the TV's menu. Keep “%s” playing (100%% gray is full white), then press Read."), false
		}
		st.Title = "Keep this brightness?"
		st.Message = fmt.Sprintf("White measures %s nits. How bright you like it is up to you, and everything else is measured against it.", nits(w.XYZ.Y))
		if hdr {
			st.Message += " In HDR most people leave Backlight at its highest, so that highlights have room."
		} else {
			st.Message += " If you want it brighter or dimmer, change the TV's Backlight, not Brightness."
		}
		pr.Label, pr.Value = "Backlight now says", s.Choice(set)
		pr.Actions = []PrepAction{{ID: "next", Label: fmt.Sprintf("Keep %s nits", nits(w.XYZ.Y)), Primary: true}, {ID: "again", Label: "I changed it, read again"}}
	case prepCheck:
		st.Title = "Is it still the same picture mode?"
		st.Message = fmt.Sprintf("Now play “%s”. A TV can switch modes when another file starts. Open the menu while it is playing and look at the picture mode.", st.Patch.File)
		pr.Actions = []PrepAction{{ID: "next", Label: fmt.Sprintf("It still says %s", mode), Primary: true}, {ID: "changed", Label: "It says something else"}}

	case prepPreset, prepGamma:
		return compareStep(s, st)
	case prepLook:
		lookStep(s, &st)

	case prepLevels:
		st.Title = "Enter Brightness and Contrast"
		st.Message = "Look them up in the TV's picture menu without changing them. The app counts from these numbers, and adjusts them later if needed."
		pr.Numbers = []string{session.Brightness, session.Contrast}
		pr.Actions = []PrepAction{next, none}
	case prepWB:
		st.Title = "Enter the 2-point white balance"
		st.Message = "Look these up without changing them. Type 0 where the TV says 0."
		pr.Numbers = session.WhiteBalanceControls
		pr.Actions = []PrepAction{next, none}
	case prepReady:
		st.Title = "The TV is ready to calibrate"
		st.Message = "These are the settings the app has noted. Next it measures the TV as it is now, and then suggests the finer changes."
		pr.Facts = prepFacts(s)
		pr.Actions = []PrepAction{{ID: "next", Label: "Start measuring", Primary: true}}
	}
	return st, false
}

// prepRead turns a screen into a reading.
func prepRead(st Step, title, message string) Step {
	st.Kind, st.Title = "read", title
	st.Message = fmt.Sprintf(message, st.Patch.File)
	return st
}

func prepFacts(s *session.Session) (out []PrepFact) {
	add := func(name, value string) {
		if value != "" {
			out = append(out, PrepFact{name, value})
		}
	}
	add("Picture mode", s.Setup.PictureMode)
	if w := prepWhite(s); w != nil {
		add("White", nits(w.XYZ.Y)+" nits")
	}
	for _, n := range []string{"Backlight", session.Preset, session.Gamma, "Local dimming", "Light sensor", "Energy saving"} {
		add(n, s.Choice(n))
	}
	if s.Setup.Format != patterns.HDR10 {
		add("SDR target", GammaName(s.Setup.SDRGamma))
	}
	for _, c := range []string{session.Brightness, session.Contrast} {
		if v, ok := s.Controls[c]; ok {
			add(c, fmtNum(v))
		}
	}
	return out
}

// GammaName is an SDR target in words.
func GammaName(g string) string {
	if g == standardSDR {
		return "BT.1886"
	}
	return "gamma " + g
}

// ---------- The viewer's preferred look ----------

// measuredGamma is the gamma a middle gray reading works out to.
func measuredGamma(mid, white session.Reading) float64 {
	return math.Log(mid.XYZ.Y/white.XYZ.Y) / math.Log(gammaLevel/100)
}

// lookTarget is the SDR target that keeps a measured look, or "" for one that
// no TV should have.
func lookTarget(g float64) string {
	best := 0.0
	for _, std := range []float64{2.2, 2.4} {
		if d := math.Abs(g - std); d <= lookSnap && (best == 0 || d < math.Abs(g-best)) {
			best = std
		}
	}
	if best == 0 {
		best = math.Round(g*10) / 10
	}
	if !(best >= minGamma && best <= maxGamma) { // also when it isn't a number
		return ""
	}
	return strconv.FormatFloat(best, 'f', 1, 64)
}

// keepsLook reports whether the target is the look that was measured, as after
// "Keep this look".
func keepsLook(s *session.Session) bool {
	g := s.Setup.SDRGamma
	if g == standardSDR {
		g = "2.4"
	}
	return g == lookTarget(measuredGamma(*newest(middleReadings(s)), *prepWhite(s)))
}

// promisedGamma is what a Gamma menu name stands for, or 0.
func promisedGamma(name string) float64 {
	name = strings.ToLower(strings.NewReplacer(" ", "", ".", "", "-", "").Replace(name))
	if name == standardSDR || name == "1886" {
		return 2.4
	}
	if len(name) == 2 {
		if v, err := strconv.Atoi(name); err == nil && v >= 16 && v <= 30 {
			return float64(v) / 10
		}
	}
	return 0
}

func lookStep(s *session.Session, st *Step) {
	mid, white := newest(middleReadings(s)), prepWhite(s)
	if mid == nil {
		*st = prepRead(*st, "Measure the middle gray", "Close the TV's menu. Keep “%s” playing, then press Read.")
		return
	}
	g := measuredGamma(*mid, *white)
	st.Title = "Do you like how light the picture is?"
	keep := lookTarget(g)
	st.Message = fmt.Sprintf("The middle gray measures %s nits, and white %s.", nits(mid.XYZ.Y), nits(white.XYZ.Y))
	if keep != "" {
		st.Message += fmt.Sprintf(" That is %.0f%%, which works out to a gamma of %.1f.", mid.XYZ.Y/white.XYZ.Y*100, g)
	}
	if want := promisedGamma(mid.Choice); keep != "" && want > 0 && math.Abs(want-g) > maxLookName {
		st.Message += fmt.Sprintf(" The TV calls this %s, which usually means about %.1f. The app goes by what it measures, not by the name.", mid.Choice, want)
	}
	if keep == "" {
		st.Message += " That is unusual, so check that the right file is playing, then redo the reading. Or pick a target below."
	} else {
		st.Message += " If you like the picture, keep it, and the app calibrates to that."
		hint := "Target: gamma " + keep + "."
		if keep != strconv.FormatFloat(g, 'f', 1, 64) {
			hint = "Target: gamma " + keep + ", the nearest standard."
		}
		st.Prep.Actions = append(st.Prep.Actions, PrepAction{ID: "keep", Label: "Keep this look", Hint: hint, Primary: true})
	}
	share := func(g float64) float64 { return math.Pow(gammaLevel/100, g) * 100 }
	compare := func(target float64) string {
		if target > g {
			return "Darker middle grays"
		}
		return "Lighter middle grays"
	}
	if keep != "2.2" {
		st.Prep.Actions = append(st.Prep.Actions, PrepAction{ID: "2.2", Label: "Aim for gamma 2.2",
			Hint: fmt.Sprintf("%s (%.0f%% of white). Common for rooms with some light.", compare(2.2), share(2.2))})
	}
	if keep != "2.4" {
		st.Prep.Actions = append(st.Prep.Actions, PrepAction{ID: standardSDR, Label: "Aim for BT.1886",
			Hint: fmt.Sprintf("%s (about %.0f%% of white). The studio standard, for dark rooms.", compare(2.4), share(2.4))})
	}
}

// ---------- Comparing the choices of one setting ----------

// prepTry is the newest reading of one choice.
type prepTry struct {
	PrepTry
	score float64 // lower is better
	side  float64 // above 0: too blue, or too light
	pass  bool
}

func sameChoice(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}

// prepTries is what was measured for the setting of the current screen, one
// entry per choice in the order they were first tried, and the best one.
func prepTries(s *session.Session) (tries []prepTry, best int) {
	rs := presetReadings(s)
	if s.Phase == prepGamma {
		rs = middleReadings(s)
	}
	white := prepWhite(s)
	for _, r := range rs {
		t := prepTry{PrepTry: PrepTry{Name: r.Choice}}
		if s.Phase == prepGamma {
			view := *s
			view.Readings = append(slices.Clone(s.Readings), *white)
			target := TargetY(&view, s.Patch(gammaLevel))
			off := r.XYZ.Y/target - 1
			t.score, t.side, t.pass = math.Abs(logNits(r.XYZ.Y)-math.Log(target)), off, math.Abs(off) <= gammaPass
			t.Result = fmt.Sprintf("%s nits, %.0f%% of white", nits(r.XYZ.Y), r.XYZ.Y/white.XYZ.Y*100)
			t.Error = fmt.Sprintf("%.0f%% too light", off*100)
			if off < 0 {
				t.Error = fmt.Sprintf("%.0f%% too dark", -off*100)
			}
		} else {
			x, y := r.XYZ.Chromaticity()
			ref := r.XYZ.Y
			if s.Setup.Format == patterns.HDR10 {
				ref = math.Max(ref, newest(prepReadings(s, 100, 0, prepBacklight)).XYZ.Y)
			}
			bal := colorsci.RGBBalance(r.XYZ, Gamut(s))
			t.score = colorsci.GrayDeltaE2000Ref(r.XYZ, ref)
			t.side, t.pass = bal.B-bal.R, t.score < s.Setup.PassDE
			t.Result = fmt.Sprintf("x %.4f, y %.4f, about %.0f K", x, y, math.Round(colorsci.CCT(r.XYZ)/50)*50)
			t.Error = fmt.Sprintf("%.1f", t.score)
		}
		if i := slices.IndexFunc(tries, func(o prepTry) bool { return sameChoice(o.Name, t.Name) }); i >= 0 {
			tries[i] = t
		} else {
			tries = append(tries, t)
		}
	}
	for i := range tries {
		if tries[i].score < tries[best].score {
			best = i
		}
	}
	if len(tries) > 0 {
		tries[best].Best = true
	}
	return tries, best
}

func compareStep(s *session.Session, st Step) (Step, bool) {
	gamma := s.Phase == prepGamma
	set, pr := prepSetting[s.Phase], st.Prep
	name := "Color Temperature"
	if gamma {
		name = session.Gamma
	}
	tries, best := prepTries(s)
	rs := presetReadings(s)
	if gamma {
		rs = middleReadings(s)
	}
	now, last := s.Choice(set), newest(rs)

	// A choice was made: it has to be set and measured once more, unless the
	// TV is still on it.
	if use, ok := strings.CutPrefix(s.Stops[prepKey(s.Phase)], prepUse); ok {
		if !sameChoice(now, use) {
			st.Title = fmt.Sprintf("Set %s to %s", name, use)
			st.Message = fmt.Sprintf("It measured closest. Keep “%s” playing and set the TV back to %s.", st.Patch.File, use)
			pr.Actions = []PrepAction{{ID: "set", Label: fmt.Sprintf("It now says %s", use), Primary: true}}
			return st, false
		}
		if last != nil && sameChoice(last.Choice, use) {
			endPrep(s, prepDone)
			return Step{}, true
		}
	}
	if last == nil || !sameChoice(last.Choice, now) {
		return prepRead(st, "Measure "+now, "Close the TV's menu. Keep “%s” playing, then press Read."), false
	}
	if gamma && len(tries) == 1 && tries[0].pass && len(prepReadings(s, gammaLevel, prepWhite(s).ID, prepGamma)) == 0 && keepsLook(s) {
		endPrep(s, prepAuto) // the target is what it does, so there is nothing to say
		return Step{}, true
	}

	pr.Label, pr.Value = name+" now says", ""
	for _, t := range tries {
		pr.Tries = append(pr.Tries, t.PrepTry)
	}
	b := tries[best]
	tooHigh, tooLow := false, false
	for _, t := range tries {
		tooHigh, tooLow = tooHigh || t.side > 0, tooLow || t.side < 0
	}
	keep := PrepAction{ID: "keep", Label: "Keep " + b.Name}
	try := PrepAction{ID: "try", Label: "I changed it, measure this one"}
	how, off := "a cooler choice. That is usually called Cool, or a lower Warm number", "too warm (too little blue)"
	if gamma {
		how, off = "a choice that makes the picture lighter. That is usually a lower number", b.Error
		if b.side > 0 {
			how = "a choice that makes the picture darker. That is usually a higher number"
		}
	} else if b.side > 0 {
		how, off = "a warmer choice. That is usually called Warm, Low, or a higher Warm number", "too cool (too much blue)"
	}
	switch {
	case b.pass:
		st.Title = fmt.Sprintf("Keep %s", b.Name)
		st.Message = fmt.Sprintf("%s is close enough, and the calibration does the rest.", b.Name)
		if gamma && len(tries) == 1 {
			// Whoever just picked another target expects to have to change something.
			st.Title = fmt.Sprintf("Leave Gamma on %s", b.Name)
			st.Message = fmt.Sprintf("You don't have to change the TV's Gamma. With %s the middle gray is %s for %s, which is close enough. If you'd like to get closer, you can try %s.",
				b.Name, b.Error, GammaName(s.Setup.SDRGamma), how)
			keep.Label = "Leave it on " + b.Name
		}
		keep.Primary = true
	case tooHigh && tooLow:
		st.Title = fmt.Sprintf("Keep %s", b.Name)
		st.Message = fmt.Sprintf("You have tried choices on both sides, and %s is the closest. If there is another one in between, you can still try it.", b.Name)
		if !gamma {
			st.Message += " The white balance takes care of what is left."
		}
		keep.Primary = true
	default:
		st.Title = fmt.Sprintf("Try another %s", name)
		st.Message = fmt.Sprintf("%s is the closest so far, but %s. In the TV's menu, pick %s. Then enter its name here.", b.Name, off, how)
		if len(tries) == 1 {
			st.Message = fmt.Sprintf("%s is %s. In the TV's menu, pick %s. Then enter its name here.", b.Name, off, how)
		}
		try.Primary = true
		keep.Label = fmt.Sprintf("No better choice, keep %s", b.Name)
	}
	pr.Actions = []PrepAction{keep, try}
	if try.Primary {
		pr.Actions = []PrepAction{try, keep}
	} else {
		pr.Label = "To try another one, pick it on the TV and enter its name here"
	}
	return st, false
}

// ---------- Answers ----------

// AnswerPrep applies what the user did on a guided setup screen.
func AnswerPrep(s *session.Session, a PrepAnswer) error {
	if !IsPrep(s.Phase) || a.Phase != s.Phase {
		return errors.New("the app has already moved on from that step")
	}
	view, err := s.Clone()
	if err != nil {
		return err
	}
	st := Next(view)
	value := strings.TrimSpace(a.Value)
	set := prepSetting[s.Phase]
	plan := prepPlan(s)

	switch a.Action {
	case "leave":
		leavePrep(s)
		return nil
	case "back":
		to := prepPrevious(s)
		if to == "" {
			return errors.New("this is the first step")
		}
		for _, p := range plan[slices.Index(plan, to):] {
			delete(s.Stops, prepKey(p))
		}
		s.Phase, s.Redoing = to, ""
		return nil
	}
	if st.Phase != a.Phase || st.Prep == nil || !slices.ContainsFunc(st.Prep.Actions, func(x PrepAction) bool { return x.ID == a.Action }) {
		return errors.New("that isn't possible in this step")
	}
	needs := fmt.Errorf("enter what the TV's %s setting says now", set)

	switch a.Action {
	case "none":
		if set != "" && s.Phase != prepLevels {
			s.Note(set, "")
		}
		endPrep(s, prepSkipped)
	case "changed":
		s.PrepFrom = s.LastID()
		for _, p := range plan {
			delete(s.Stops, prepKey(p))
		}
		s.Stops[prepKey(prepChanged)] = prepDone
		s.Phase = prepMode
	case "again":
		if value != "" {
			s.Note(set, value)
		}
		s.PrepFrom = s.LastID()
	case "keep", "2.2", standardSDR:
		if s.Phase == prepLook {
			target := a.Action
			if target == "keep" {
				target = lookTarget(measuredGamma(*newest(middleReadings(s)), *prepWhite(s)))
			}
			s.Setup.SDRGamma = target
			endPrep(s, prepDone)
			return nil
		}
		tries, best := prepTries(s)
		s.Stops[prepKey(s.Phase)] = prepUse + tries[best].Name
	case "set":
		use := strings.TrimPrefix(s.Stops[prepKey(s.Phase)], prepUse)
		_, err := s.AddChoice(set, use, true)
		return err
	case "try":
		if value == "" {
			return needs
		}
		if sameChoice(value, s.Choice(set)) {
			return fmt.Errorf("%s is the one just measured. Pick another choice on the TV, then enter its name", value)
		}
		_, err := s.AddChoice(set, value, false)
		return err
	case "next":
		return prepNext(s, set, value, a.Values, st.Prep.Numbers, needs)
	}
	return nil
}

func prepNext(s *session.Session, set, value string, values map[string]float64, numbers []string, needs error) error {
	switch s.Phase {
	case prepMode:
		if value == "" {
			return needs
		}
		if s.Setup.PictureMode != value {
			s.PrepFrom = s.LastID() // readings of another mode
		}
		s.Setup.PictureMode = value
		delete(s.Stops, prepKey(prepChanged))
	case prepLevels, prepWB:
		for _, c := range numbers {
			v, ok := values[c]
			if !ok {
				return fmt.Errorf("enter a number for %s", c)
			}
			if err := s.Correct(c, v); err != nil {
				return err
			}
		}
	case prepBacklight:
		if value != "" { // nice to have on record, not needed
			s.Note(set, value)
		}
	case prepPresetName, prepGammaName:
		if value == "" {
			return needs
		}
		// Coming back to fix the name: nothing changed on the TV.
		old := s.Choice(set)
		phases := []string{prepBacklight, prepPreset}
		if set == session.Gamma {
			phases = []string{prepLook, prepGamma}
		}
		for i := range s.Readings {
			if r := &s.Readings[i]; slices.Contains(phases, r.Phase) && r.Choice != "" && sameChoice(r.Choice, old) {
				r.Choice = value
			}
		}
		s.Note(set, value)
	case prepSensor, prepEnergy, prepDimming, prepCurve:
		if value == "" {
			return needs
		}
		s.Note(set, value)
	}
	endPrep(s, prepDone)
	return nil
}
