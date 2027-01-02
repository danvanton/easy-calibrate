// Package session holds everything recorded during one calibration of one
// input and picture mode: setup, snapshots, readings and menu adjustments.
// It is saved to disk after every change, since the app can't read the TV's
// menus and this log is the only record.
package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/danvanton/easy-calibrate/internal/colorsci"
	"github.com/danvanton/easy-calibrate/internal/patterns"
)

// Level sets how eager the stop rule is.
type Level string

const (
	Quick    Level = "quick"
	Thorough Level = "thorough"
)

// Setup is what the user tells the app before starting.
type Setup struct {
	// Monitor: a computer monitor. The app shows the patterns on it, and its
	// white balance is one Red, Green and Blue control, from 0 to RGBMax.
	Monitor bool    `json:"monitor,omitempty"`
	RGBMax  float64 `json:"rgbMax,omitempty"`

	TV          string             `json:"tv"`          // "Hisense 55U8H"
	Input       string             `json:"input"`       // "Built-in Google TV apps (USB player)"
	PictureMode string             `json:"pictureMode"` // "Filmmaker", "Dolby Vision Dark"...
	Format      patterns.Format    `json:"format"`      // sdr or hdr10
	Preset      string             `json:"preset"`      // color temperature preset, "Warm1"
	Settings    map[string]string  `json:"settings"`    // other controls that affect readings
	Level       Level              `json:"level"`
	PassDE      float64            `json:"passDE"`      // pass threshold, 3.0 by default
	SDRGamma    string             `json:"sdrGamma"`    // what SDR is scored against: "bt1886", or a gamma such as "2.2"
	Step        float64            `json:"step"`        // gray plan step, percent
	GainLevel   float64            `json:"gainLevel"`   // patch used for Gain, default 80
	OffsetLevel float64            `json:"offsetLevel"` // patch used for Offset, default 20
	Guided      bool               `json:"guided"`      // go through the TV's settings one by one first
	BeforeSweep bool               `json:"beforeSweep"` // measure the full grayscale first
	Brightness  bool               `json:"brightness"`  // set Brightness and check Contrast before the white balance
	Color       bool               `json:"color"`       // calibrate colors after the grayscale
	Videos      bool               `json:"videos"`      // the USB stick has the videos with all patterns in one file
	Hold        float64            `json:"hold"`        // seconds each pattern is up in those videos, 0 for the usual
	Controls    map[string]float64 `json:"controls"`    // starting white balance and color tuner values
	Meter       string             `json:"meter"`       // filled in by the app
	MeterKind   string             `json:"meterKind"`   // "spotread" or "sim"
	MeterPath   string             `json:"meterPath"`   // spotread path, if not the default
	Screen      string             `json:"screen"`      // kind of screen, such as "qled", or "" if not known
	DisplayType string             `json:"displayType"` // spotread -y value
	TypeName    string             `json:"typeName"`    // what the meter called it: the values can change
	Correction  string             `json:"correction"`  // .ccss or .ccmx file
	MeterMode   string             `json:"meterMode"`   // session or oneshot
}

// Normalize fills defaults.
func (s *Setup) Normalize() {
	if s.Monitor {
		s.Guided = false // its screens are written for TVs
		s.Videos = false // the app shows the patterns itself
		if s.Format == "" {
			s.Format = patterns.SDR
		}
		if s.SDRGamma == "" {
			s.SDRGamma = "2.2"
		}
		if s.GainLevel <= 0 {
			s.GainLevel = 100 // white itself: nothing else corrects it
		}
		if s.RGBMax <= 0 {
			s.RGBMax = 100
		}
	}
	if s.Format == "" {
		s.Format = patterns.HDR10
	}
	if s.Level == "" {
		s.Level = Quick
	}
	if s.PassDE <= 0 {
		s.PassDE = 3.0
	}
	if s.SDRGamma == "" {
		s.SDRGamma = "bt1886"
	}
	if s.Step <= 0 {
		s.Step = 10
	}
	if s.GainLevel <= 0 {
		s.GainLevel = 80
	}
	if s.OffsetLevel <= 0 {
		s.OffsetLevel = 20
	}
	if s.Settings == nil {
		s.Settings = map[string]string{}
	}
	if s.Controls == nil {
		s.Controls = map[string]float64{}
	}
	if s.Monitor {
		for _, c := range s.GainControls() {
			if _, ok := s.Controls[c]; !ok {
				s.Controls[c] = s.RGBMax
			}
		}
	}
	names := s.BalanceControls()
	if s.Color && !s.Monitor { // a monitor's may not start at 0, so the guidance asks
		names = append([]string{}, names...)
		for _, c := range patterns.ColorNames {
			names = append(names, s.ColorControls(c)...)
		}
	}
	for _, c := range names {
		if _, ok := s.Controls[c]; !ok {
			s.Controls[c] = 0
		}
	}
}

// WhiteBalanceControls are the 2-point controls the guidance uses.
var WhiteBalanceControls = []string{"Red Gain", "Green Gain", "Blue Gain", "Red Offset", "Green Offset", "Blue Offset"}

// The picture controls set before the white balance. They aren't filled in with
// 0 like the others: without a starting value the guidance asks for it.
const (
	Brightness = "Brightness"
	Contrast   = "Contrast"
	Gamma      = "Gamma" // picked by name, so its value is kept with the text settings
	Preset     = "Color temperature"
)

// BalanceControls are the white balance controls of what is being calibrated.
func (s *Setup) BalanceControls() []string {
	if s.Monitor {
		return []string{"Red", "Green", "Blue"}
	}
	return WhiteBalanceControls
}

// GainControls are those that work on the bright grays: red, green and blue.
func (s *Setup) GainControls() []string { return s.BalanceControls()[:3] }

// ColorControls are the color tuner (CMS) controls for one color.
func (s *Setup) ColorControls(color string) []string {
	if s.Monitor {
		return []string{color + " Hue", color + " Saturation"}
	}
	return []string{color + " Hue", color + " Saturation", color + " Brightness"}
}

// FineControls are the multi-point white balance controls for one gray level.
func FineControls(level float64) []string {
	l := " " + strconv.FormatFloat(level, 'f', -1, 64) + "%"
	return []string{"Red" + l, "Green" + l, "Blue" + l}
}

// Eval is a reading turned into numbers.
type Eval struct {
	DE        float64          `json:"de"`        // white balance error, delta E 2000
	Balance   colorsci.Balance `json:"balance"`   // RGB balance, percent
	CCT       float64          `json:"cct"`       //
	Y         float64          `json:"y"`         // nits
	TargetY   float64          `json:"targetY"`   // nits, 0 if not known yet
	LumErrPct float64          `json:"lumErrPct"` // (Y - TargetY) / TargetY, percent
	X         float64          `json:"x"`
	Yc        float64          `json:"yc"` // chromaticity y

	// Color patches only. DE is then the whole color error, including
	// luminance, and Balance and CCT are not set.
	TargetX  float64 `json:"targetX,omitempty"`
	TargetYc float64 `json:"targetYc,omitempty"`
	SatPct   float64 `json:"satPct,omitempty"` // CIELAB chroma against the target, percent
	HueDeg   float64 `json:"hueDeg,omitempty"` // CIELAB hue angle against the target, degrees
}

// Reading is one meter reading in the session.
type Reading struct {
	ID    int          `json:"id"`
	Phase string       `json:"phase"`
	Cycle int          `json:"cycle"`
	Level float64      `json:"level"`
	Color string       `json:"color,omitempty"` // "" for gray steps
	XYZ   colorsci.XYZ `json:"xyz"`
	Raw   string       `json:"raw"`
	Time  time.Time    `json:"time"`
	Eval  Eval         `json:"eval"`
	// Warning says why the reading looks wrong, if it does.
	Warning string `json:"warning,omitempty"`
	// Choice is what the setting being compared was set to (guided setup).
	Choice string `json:"choice,omitempty"`
}

// Adjustment is one menu change, tied to the readings around it.
type Adjustment struct {
	ID            int       `json:"id"`
	Phase         string    `json:"phase"`
	Cycle         int       `json:"cycle"`
	Control       string    `json:"control"`
	Before        float64   `json:"before"`
	After         float64   `json:"after"`
	ReadingBefore int       `json:"readingBefore"`          // reading ID, 0 if none
	ReadingAfter  int       `json:"readingAfter"`           // filled in by the next reading
	Suggested     bool      `json:"suggested"`              // matched the app's suggestion
	Recorded      *float64  `json:"recorded,omitempty"`     // the value first entered, if it was corrected later
	ChoiceBefore  string    `json:"choiceBefore,omitempty"` // for settings picked by name
	ChoiceAfter   string    `json:"choiceAfter,omitempty"`
	New           bool      `json:"new,omitempty"` // the value before wasn't known, so Before means nothing
	Time          time.Time `json:"time"`
}

// Snapshot is every recorded setting at one point in time.
type Snapshot struct {
	Time     time.Time          `json:"time"`
	Preset   string             `json:"preset"`
	Settings map[string]string  `json:"settings"`
	Controls map[string]float64 `json:"controls"`
}

// CycleSummary records the state at the end of each Gain/Offset round, so the
// best overall set can be recommended if the two keep trading error.
type CycleSummary struct {
	Cycle    int                `json:"cycle"`
	GainDE   float64            `json:"gainDE"`
	OffsetDE float64            `json:"offsetDE"`
	Controls map[string]float64 `json:"controls"`
}

// Session is one calibration of one input, picture mode and signal type.
type Session struct {
	ID          string              `json:"id"`
	Created     time.Time           `json:"created"`
	Updated     time.Time           `json:"updated"`
	Setup       Setup               `json:"setup"`
	Start       Snapshot            `json:"start"`
	End         *Snapshot           `json:"end,omitempty"`
	Controls    map[string]float64  `json:"controls"` // current values
	Sensitivity map[string]float64  `json:"sensitivity"`
	Response    map[string]Response `json:"response,omitempty"`  // learned effect of the color controls
	Learned     map[int]bool        `json:"learned"`             // adjustment IDs already used for sensitivity
	Limits      map[string]Limit    `json:"limits,omitempty"`    // where controls stop having an effect
	Ends        map[string]Limit    `json:"ends,omitempty"`      // where the menu stops, by EndName
	ToEnd       *EndMove            `json:"toEnd,omitempty"`     // still to be set on the TV
	TouchUp     *TouchUp            `json:"touchUp,omitempty"`   // colors that got worse after they were set
	GainLevel   float64             `json:"gainLevel,omitempty"` // patch chosen for Gain, 0 until it is
	Phase       string              `json:"phase"`
	Cycle       int                 `json:"cycle"`
	FinePoints  int                 `json:"finePoints,omitempty"` // 10 or 20 while and after fine-tuning
	FineRound   int                 `json:"fineRound,omitempty"`  // times fine-tuning was started
	SweepFrom   int                 `json:"sweepFrom,omitempty"`  // readings up to this ID belong to an earlier final sweep
	PrepFrom    int                 `json:"prepFrom,omitempty"`   // guided setup readings up to this ID are out of date
	Noise       float64             `json:"noise"`
	Stops       map[string]string   `json:"stops"` // "gain/1" -> reason
	Cycles      []CycleSummary      `json:"cycles"`
	Readings    []Reading           `json:"readings"`
	Adjustments []Adjustment        `json:"adjustments"`
	Notes       []string            `json:"notes"`
	Undo        []UndoPoint         `json:"undo,omitempty"`      // state before each of the newest readings
	Discarded   []Reading           `json:"discarded,omitempty"` // readings that were redone
	Redoing     string              `json:"redoing,omitempty"`   // phase of a reading being redone
	Video       *VideoRun           `json:"video,omitempty"`     // the last sweep read from one video
	Finder      *Finder             `json:"finder,omitempty"`    // which gray each fine-tuning control changes
	Ended       bool                `json:"ended,omitempty"`     // put away by the user, so the app doesn't offer to go on with it

	path string
}

// TouchUp is the offer to adjust some colors again. It is replaced, never
// changed, because undo points share it.
type TouchUp struct {
	Colors []string           `json:"colors"`
	Was    map[string]float64 `json:"was"`             // error when each was set
	Cycle  int                `json:"cycle,omitempty"` // of the color phases, once it was accepted
	From   int                `json:"from,omitempty"`  // final color readings up to this ID are from before it
}

// LastColorReading is the newest reading of a color in a phase, or nil.
func (s *Session) LastColorReading(phase, color string) *Reading {
	for i := len(s.Readings) - 1; i >= 0; i-- {
		if r := s.Readings[i]; r.Phase == phase && r.Color == color {
			return &r
		}
	}
	return nil
}

// VideoRun says how reading a sweep from one video went.
type VideoRun struct {
	Phase  string `json:"phase"`
	From   int    `json:"from"`   // SweepFrom at the time, which tells sweeps apart
	Missed int    `json:"missed"` // patterns that were over before the meter could read them
}

// Finder is the test that finds which gray each multi-point control changes.
type Finder struct {
	Points int           `json:"points"`          // 10 or 20
	Base   []FinderGray  `json:"base,omitempty"`  // before the controls were moved
	After  []FinderGray  `json:"after,omitempty"` // and after
	Map    []ControlGray `json:"map,omitempty"`   // what was found; empty if they are where their names say, or it isn't known
	Result string        `json:"result,omitempty"`
	Done   bool          `json:"done"`
}

// FinderGray is one gray of that test.
type FinderGray struct {
	Level float64      `json:"level"`
	XYZ   colorsci.XYZ `json:"xyz"`
}

// ControlGray says which gray a control changes, both in percent.
type ControlGray struct {
	Control float64 `json:"control"`
	Gray    float64 `json:"gray"`
}

// Response is what one click of a color control does to its color, in CIELAB
// lightness, chroma and hue angle (degrees).
type Response struct {
	L float64 `json:"l"`
	C float64 `json:"c"`
	H float64 `json:"h"`
}

// Limit is the range a control was seen to work in. Beyond it, changes did
// nothing. nil means no end was found.
type Limit struct {
	Up   *float64 `json:"up,omitempty"`
	Down *float64 `json:"down,omitempty"`
}

// New starts a session from a setup.
func New(setup Setup, dir string) *Session {
	setup.Normalize()
	now := time.Now()
	controls := map[string]float64{}
	for k, v := range setup.Controls {
		controls[k] = v
	}
	s := &Session{
		ID:          now.Format("20060102-150405"),
		Created:     now,
		Setup:       setup,
		Controls:    controls,
		Sensitivity: map[string]float64{},
		Response:    map[string]Response{},
		Stops:       map[string]string{},
		Cycle:       1,
		Start:       Snapshot{Time: now, Preset: setup.Preset, Settings: copyS(setup.Settings), Controls: copyF(controls)},
	}
	if dir != "" {
		// IDs are to the second; add a suffix so a second session started in
		// the same second doesn't overwrite the first one's file.
		base := s.ID
		for n := 2; ; n++ {
			if _, err := os.Stat(filepath.Join(dir, s.ID+".json")); errors.Is(err, os.ErrNotExist) {
				break
			}
			s.ID = fmt.Sprintf("%s-%d", base, n)
		}
		s.path = filepath.Join(dir, s.ID+".json")
	}
	return s
}

// Plan is the gray plan for this session.
func (s *Session) Plan() []patterns.Patch {
	plan := patterns.Grayscale(s.Setup.Format, s.Setup.Step)
	if s.Setup.Monitor {
		return patterns.OnScreen(plan)
	}
	return plan
}

// ColorPlan is the color patches for this session, numbered after the gray
// steps, or nil when colors aren't being calibrated.
func (s *Session) ColorPlan() []patterns.Patch {
	if !s.Setup.Color {
		return nil
	}
	plan := patterns.Colors(s.Setup.Format, len(s.Plan())+1)
	if s.Setup.Monitor {
		return patterns.OnScreen(plan)
	}
	return plan
}

// FullPlan is every patch a sweep reads: the gray steps, then the colors.
func (s *Session) FullPlan() []patterns.Patch { return append(s.Plan(), s.ColorPlan()...) }

// ColorPatch returns the patch for a color.
func (s *Session) ColorPatch(color string) (patterns.Patch, bool) {
	for _, p := range s.ColorPlan() {
		if p.Color == color {
			return p, true
		}
	}
	return patterns.Patch{}, false
}

// Patch returns the gray patch nearest a level.
func (s *Session) Patch(level float64) patterns.Patch {
	p, _ := patterns.Find(s.Plan(), level)
	return p
}

// AddReading stores a reading, with the state before it so that it can be
// redone, and links it to a pending adjustment.
func (s *Session) AddReading(r Reading) Reading {
	r.ID = s.LastID() + 1
	if r.Phase == "" {
		r.Phase = s.Phase
	}
	if r.Cycle == 0 {
		r.Cycle = s.Cycle
	}
	for i := range s.Adjustments {
		a := &s.Adjustments[i]
		if a.ReadingAfter == 0 && a.Phase == r.Phase && a.Cycle == r.Cycle {
			a.ReadingAfter = r.ID
		}
	}
	s.Undo = append(s.Undo, s.MarkUndo(r.ID))
	if n := len(s.Undo) - maxUndo; n > 0 {
		s.Undo = append([]UndoPoint(nil), s.Undo[n:]...)
	}
	s.Redoing = ""
	s.Readings = append(s.Readings, r)
	return r
}

// LastID is the highest reading ID used so far, 0 if none. IDs of discarded
// readings aren't used again.
func (s *Session) LastID() int {
	id := 0
	for _, rs := range [][]Reading{s.Readings, s.Discarded} {
		for _, r := range rs {
			id = max(id, r.ID)
		}
	}
	return id
}

// ControlName is the name a control is kept under. Names can be typed by hand,
// and "brightness" is the same control as "Brightness".
func (s *Session) ControlName(name string) string {
	name = strings.TrimSpace(name)
	for _, c := range []string{Brightness, Contrast} {
		if strings.EqualFold(c, name) {
			return c
		}
	}
	if _, ok := s.Controls[name]; ok {
		return name
	}
	for _, c := range slices.Sorted(maps.Keys(s.Controls)) {
		if strings.EqualFold(c, name) {
			return c
		}
	}
	return name
}

// AddAdjustment logs a menu change and updates the current values.
func (s *Session) AddAdjustment(control string, after float64, suggested bool) (Adjustment, error) {
	control = s.ControlName(control)
	if control == "" {
		return Adjustment{}, errors.New("control name is empty")
	}
	before, had := s.Controls[control]
	a := Adjustment{
		ID: len(s.Adjustments) + 1, Phase: s.Phase, Cycle: s.Cycle, Control: control,
		Before: before, After: after, Suggested: suggested, Time: time.Now(),
		New: !had && (control == Brightness || control == Contrast), // the others are taken to start at 0
	}
	if last := s.LastReading(s.Phase, s.Cycle); last != nil {
		a.ReadingBefore = last.ID
	}
	s.Controls[control] = after
	s.ToEnd = nil
	s.reached(control, after)
	s.Adjustments = append(s.Adjustments, a)
	return a, nil
}

// settingKey is the name a setting is noted under in Setup, which can be
// longer: "Gamma / ST.2084" is Gamma.
func (s *Session) settingKey(name string) string {
	for _, k := range slices.Sorted(maps.Keys(s.Setup.Settings)) {
		first, _, _ := strings.Cut(k, "/")
		if strings.EqualFold(strings.TrimSpace(first), name) {
			return k
		}
	}
	return name
}

// Choice is what a setting that is picked by name is set to, "" if not known.
func (s *Session) Choice(name string) string {
	if name == Preset {
		return strings.TrimSpace(s.Setup.Preset)
	}
	return strings.TrimSpace(s.Setup.Settings[s.settingKey(name)])
}

// AddChoice logs a change of a setting that is picked by name.
func (s *Session) AddChoice(name, choice string, suggested bool) (Adjustment, error) {
	if choice = strings.TrimSpace(choice); choice == "" {
		return Adjustment{}, errors.New("enter what the TV shows now")
	}
	a := Adjustment{
		ID: len(s.Adjustments) + 1, Phase: s.Phase, Cycle: s.Cycle, Control: name,
		ChoiceBefore: s.Choice(name), ChoiceAfter: choice, Suggested: suggested, Time: time.Now(),
	}
	if last := s.LastReading(s.Phase, s.Cycle); last != nil {
		a.ReadingBefore = last.ID
	}
	s.setChoice(name, choice)
	s.Adjustments = append(s.Adjustments, a)
	return a, nil
}

// CorrectChoice fixes the recorded choice without a change on the TV.
func (s *Session) CorrectChoice(name, choice string) error {
	if choice = strings.TrimSpace(choice); choice == "" {
		return errors.New("enter what the TV shows now")
	}
	key := s.settingKey(name)
	s.setChoice(name, choice)
	if s.End != nil {
		if s.End.Settings == nil {
			s.End.Settings = map[string]string{}
		}
		s.End.Settings[key] = choice
	}
	for i := len(s.Adjustments) - 1; i >= 0; i-- {
		if a := &s.Adjustments[i]; a.Control == name && a.ChoiceAfter != "" {
			a.ChoiceAfter, a.Suggested = choice, false
			return nil
		}
	}
	if s.Start.Settings == nil {
		s.Start.Settings = map[string]string{}
	}
	s.Start.Settings[key] = choice
	return nil
}

// Note records what a setting says without logging it as a change.
func (s *Session) Note(name, value string) { s.setChoice(name, strings.TrimSpace(value)) }

func (s *Session) setChoice(name, choice string) {
	if name == Preset {
		s.Setup.Preset = choice
		return
	}
	key := s.settingKey(name)
	if s.Setup.Settings == nil {
		s.Setup.Settings = map[string]string{}
	}
	s.Setup.Settings[key] = choice
}

// Correct fixes the recorded value of a control that the TV already shows
// differently. No menu was changed, so it isn't a change to learn from:
// instead the entry that was wrong is fixed, which is the control's last
// change, or its starting value if it wasn't changed yet.
func (s *Session) Correct(control string, value float64) error {
	control = s.ControlName(control)
	if control == "" {
		return errors.New("control name is empty")
	}
	old, had := s.Controls[control]
	if had && old == value {
		return nil
	}
	s.Controls[control] = value
	s.ToEnd = nil
	s.reached(control, value)
	since := 0 // rounds from here on were summed up with the wrong value
	last := -1
	for i, a := range s.Adjustments {
		if a.Control == control {
			last = i
		}
	}
	if last >= 0 {
		a := &s.Adjustments[last]
		if a.Recorded == nil {
			a.Recorded = &old
		}
		a.After, a.Suggested = value, false
		since = a.Cycle
		if s.Learned[a.ID] {
			delete(s.Sensitivity, SensName(control))
			delete(s.Response, control)
		}
		for _, u := range s.Undo { // a redo mustn't bring it back
			if u.Learned[a.ID] {
				delete(u.Sensitivity, SensName(control))
				delete(u.Response, control)
			}
		}
	} else {
		if s.Start.Controls == nil {
			s.Start.Controls = map[string]float64{}
		}
		s.Start.Controls[control] = value
	}
	delete(s.Limits, control) // they were in terms of the old numbers
	for _, u := range s.Undo {
		delete(u.Limits, control)
	}
	if s.End != nil && had && s.End.Controls[control] == old {
		s.End.Controls[control] = value // the final sweep measured this value
	}
	for _, c := range s.Cycles {
		if c.Cycle >= since && had && c.Controls[control] == old {
			c.Controls[control] = value
		}
	}
	return nil
}

// SensName is where a control's sensitivity is kept. Multi-point controls
// share one per channel, so each gray step starts from what the last taught.
func SensName(control string) string {
	if color, _, ok := strings.Cut(control, " "); ok && strings.HasSuffix(control, "%") {
		return color + " multi-point"
	}
	return control
}

// LastReading returns the newest reading in a phase and cycle.
func (s *Session) LastReading(phase string, cycle int) *Reading {
	for i := len(s.Readings) - 1; i >= 0; i-- {
		r := &s.Readings[i]
		if r.Phase == phase && r.Cycle == cycle {
			return r
		}
	}
	return nil
}

// PhaseReadings returns the readings of a phase and cycle, oldest first.
func (s *Session) PhaseReadings(phase string, cycle int) []Reading {
	var out []Reading
	for _, r := range s.Readings {
		if r.Phase == phase && r.Cycle == cycle {
			out = append(out, r)
		}
	}
	return out
}

// PhaseAdjustments returns the adjustments of a phase and cycle.
func (s *Session) PhaseAdjustments(phase string, cycle int) []Adjustment {
	var out []Adjustment
	for _, a := range s.Adjustments {
		if a.Phase == phase && a.Cycle == cycle {
			out = append(out, a)
		}
	}
	return out
}

// Reading returns a reading by ID.
func (s *Session) Reading(id int) *Reading {
	for i := range s.Readings {
		if s.Readings[i].ID == id {
			return &s.Readings[i]
		}
	}
	return nil
}

// Save writes the session to its file, atomically.
func (s *Session) Save() error {
	if s.path == "" {
		return nil
	}
	s.Updated = time.Now()
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// Clone returns a deep copy that is not tied to the session file, so changes
// to it (for example by working out the next step) are never saved.
func (s *Session) Clone() (*Session, error) {
	b, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	var c Session
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, err
	}
	c.fillMaps()
	return &c, nil
}

func (s *Session) fillMaps() {
	if s.Controls == nil {
		s.Controls = map[string]float64{}
	}
	if s.Sensitivity == nil {
		s.Sensitivity = map[string]float64{}
	}
	if s.Response == nil {
		s.Response = map[string]Response{}
	}
	if s.Stops == nil {
		s.Stops = map[string]string{}
	}
}

// Path is where the session is saved.
func (s *Session) Path() string { return s.path }

// Load reads a session file.
func Load(path string) (*Session, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var s Session
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	s.path = path
	s.fillMaps()
	return &s, nil
}

// Latest returns the most recently updated session in dir, or nil.
func Latest(dir string) (*Session, error) {
	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	if len(files) == 0 {
		return nil, nil
	}
	var newest string
	var newestTime time.Time
	// Files can share a timestamp (Windows clocks are coarse); the later ID
	// wins then, so compare without ".json" to put "x" before "x-2".
	sort.Slice(files, func(i, j int) bool {
		return strings.TrimSuffix(files[i], ".json") < strings.TrimSuffix(files[j], ".json")
	})
	for _, f := range files {
		fi, err := os.Stat(f)
		if err != nil {
			continue
		}
		if newest == "" || !fi.ModTime().Before(newestTime) {
			newest, newestTime = f, fi.ModTime()
		}
	}
	if newest == "" {
		return nil, nil
	}
	return Load(newest)
}

// DefaultDir is where sessions are kept.
func DefaultDir() string {
	base, err := os.UserConfigDir()
	if err != nil {
		base = "."
	}
	return filepath.Join(base, "easy-calibrate", "sessions")
}

func copyS(m map[string]string) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func copyF(m map[string]float64) map[string]float64 {
	out := make(map[string]float64, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// CopyControls returns a copy of the current control values.
func (s *Session) CopyControls() map[string]float64 { return copyF(s.Controls) }

// Begin records the start snapshot again, once the guided setup is through.
func (s *Session) Begin() {
	s.Start = Snapshot{Time: time.Now(), Preset: s.Setup.Preset, Settings: copyS(s.Setup.Settings), Controls: copyF(s.Controls)}
}

// Finish records the end snapshot.
func (s *Session) Finish() {
	s.End = &Snapshot{Time: time.Now(), Preset: s.Setup.Preset, Settings: copyS(s.Setup.Settings), Controls: copyF(s.Controls)}
}
