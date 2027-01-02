package hdr

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/danvanton/easy-calibrate/internal/meter"
)

// Phase is where a calibration is.
type Phase string

const (
	Idle      Phase = ""         // nothing going on
	Placing   Phase = "place"    // the square is up, to put the meter on
	Measuring Phase = "measure"  // reading the monitor as it is
	Review    Phase = "review"   // measured; nothing changed yet
	Loading   Phase = "load"     // Windows is taking the new profile
	Checking  Phase = "check"    // reading with the correction on
	Done      Phase = "done"     // the correction is on
	Reverted  Phase = "reverted" // it made things worse, so it was taken off
)

// State is a calibration, for the page and the file it is saved in.
type State struct {
	Phase    Phase   `json:"phase"`
	ID       string  `json:"id"`
	SDR      bool    `json:"sdr,omitempty"` // with HDR off
	Display  Display `json:"display"`
	Meter    string  `json:"meter"`
	Progress int     `json:"progress"` // patches read
	Total    int     `json:"total"`
	Patch    string  `json:"patch,omitempty"` // being read
	Dim      float64 `json:"dim,omitempty"`   // what Windows left of the light while measuring (dim.go)
	// Told is the peak and full-screen white that Windows was told while
	// measuring, in nits. Only set where it changes the picture (dim.go).
	Told    [2]float64 `json:"told,omitzero"`
	Options Options    `json:"options"`
	Profile string     `json:"profile,omitempty"` // the one made
	NewPeak float64    `json:"newPeak,omitempty"` // brightest white it allows
	Before  []Reading  `json:"before,omitempty"`
	After   []Reading  `json:"after,omitempty"`
	Notes   []string   `json:"notes,omitempty"`
	Error   string     `json:"error,omitempty"`
	Busy    bool       `json:"busy,omitempty"` // something is running, so this will change
	// Guide is there if the monitor's own settings come first (guided.go).
	Guide *Guide `json:"guide,omitempty"`

	// Worked out from the readings.
	BeforeScore  *Score   `json:"beforeScore,omitempty"`
	AfterScore   *Score   `json:"afterScore,omitempty"`
	BeforeResult []Result `json:"beforeResult,omitempty"`
	AfterResult  []Result `json:"afterResult,omitempty"`
}

// undo is what it takes to put a display back. It is on disk before anything
// is changed in Windows, so it survives a crash.
type undo struct {
	Name     string   `json:"name"`              // the monitor's
	Original string   `json:"original"`          // default profile before the app's first one, "" for none
	Ours     []string `json:"ours"`              // profiles the app added
	Current  string   `json:"current"`           // the app's profile in use, "" if none
	Neutral  string   `json:"neutral,omitempty"` // in use only while measuring
}

// Runner does one calibration at a time.
type Runner struct {
	sys System
	sdr bool   // calibrates with HDR off
	dir string // where runs and undo.json are kept, "" to keep nothing

	// Settle is the wait after a patch appears, longer for dark ones.
	Settle time.Duration
	// LoadWait is how long Windows gets to take a profile before HDR is
	// switched off and on.
	LoadWait time.Duration

	mu     sync.Mutex
	st     State
	undos  map[string]undo
	m      meter.Meter
	screen Screen
	cancel context.CancelFunc
	named  time.Time // the time in the newest profile name
	busy   bool
	done   chan struct{} // closed when the work in progress ends

	// CompareFor is how long a correction stays off to compare (compare.go).
	CompareFor  time.Duration
	comparing   string      // the display whose correction is off for that
	switching   bool        // Compare is what is busy
	compareEnds *time.Timer // switches it back on
}

// NewRunner makes one that keeps its files in dir. The System must be for the
// same mode, HDR or SDR.
func NewRunner(sys System, sdr bool, dir string) *Runner {
	r := &Runner{sys: sys, sdr: sdr, dir: dir, Settle: 1200 * time.Millisecond, LoadWait: 3 * time.Second, CompareFor: compareFor, undos: map[string]undo{}}
	if dir != "" {
		if b, err := os.ReadFile(filepath.Join(dir, "undo.json")); err == nil {
			if err := json.Unmarshal(b, &r.undos); err != nil {
				log.Printf("reading undo.json: %v", err)
			}
		}
	}
	return r
}

func (r *Runner) saveUndos() error {
	if r.dir == "" {
		return nil
	}
	return writeJSON(filepath.Join(r.dir, "undo.json"), r.undos)
}

func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path+".tmp", b, 0o644); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

// Recover takes off a neutral profile that was left on because the app or the
// computer stopped while measuring.
func (r *Runner) Recover() {
	r.mu.Lock()
	var keys []string
	for key, u := range r.undos {
		if u.Neutral != "" {
			keys = append(keys, key)
		}
	}
	r.mu.Unlock()
	for _, key := range keys {
		if err := r.endNeutral(key); err != nil {
			log.Printf("putting the color profile back: %v", err)
		}
	}
}

// Installed is a display that has one of the app's corrections.
type Installed struct {
	Key      string `json:"key"`
	Name     string `json:"name"`
	Profile  string `json:"profile"`
	Original string `json:"original"`
}

// Installed lists the displays with a correction.
func (r *Runner) Installed() []Installed {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []Installed{}
	for k, u := range r.undos {
		if u.Current != "" {
			out = append(out, Installed{k, u.Name, u.Current, u.Original})
		}
	}
	slices.SortFunc(out, func(a, b Installed) int { return strings.Compare(a.Name+a.Key, b.Name+b.Key) })
	return out
}

// State returns a copy with the scores filled in.
func (r *Runner) State() State {
	r.mu.Lock()
	defer r.mu.Unlock()
	st := r.st.scored()
	st.Busy = r.busy
	return st
}

func (st State) scored() State {
	evaluate := scienceOf(st.SDR).evaluate
	if st.Phase != Measuring && len(st.Before) > 0 {
		s, res := evaluate(st.Before, st.Options)
		st.BeforeScore, st.BeforeResult = &s, res
	}
	if st.Phase != Checking && len(st.After) > 0 {
		s, res := evaluate(st.After, st.Options)
		st.AfterScore, st.AfterResult = &s, res
	}
	return st
}

var errBusy = errors.New("wait until the current step is finished, or stop it")

// start runs f on its own, unless something is running already. The phase is
// set before it returns, so that nobody sees the old one and thinks that
// nothing happened. f gets the state from before.
func (r *Runner) start(from []Phase, to Phase, f func(context.Context, State) error) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.busy {
		return errBusy
	}
	if !slices.Contains(from, r.st.Phase) {
		return errors.New("that isn't the next step. Reload the page")
	}
	ctx, cancel := context.WithCancel(context.Background())
	r.busy, r.cancel, r.done = true, cancel, make(chan struct{})
	r.st.Error = ""
	was := r.st
	r.st.Phase = to
	done := r.done
	go func() {
		defer close(done)
		defer cancel()
		err := f(ctx, was)
		r.mu.Lock()
		defer r.mu.Unlock()
		r.busy, r.cancel = false, nil
		r.st.Patch = ""
		if errors.Is(err, ErrStopped) && slices.Contains(guidePhases, r.st.Phase) {
			r.st.Error = "Stopped, because the patterns were clicked or Esc was pressed. Measure again when you're ready."
		} else if errors.Is(err, ErrStopped) {
			r.st.Error = "Stopped, because the patterns were clicked or Esc was pressed. Your color profile is the same as before."
		} else if err != nil && !errors.Is(err, context.Canceled) {
			r.st.Error = err.Error()
		}
		r.save()
	}()
	return nil
}

func (r *Runner) save() {
	if r.dir == "" || r.st.ID == "" || (len(r.st.Before) == 0 && r.st.Guide == nil) {
		return
	}
	if err := writeJSON(filepath.Join(r.dir, r.st.ID+".json"), r.st.scored()); err != nil {
		log.Printf("saving the calibration: %v", err)
	}
}

// Begin shows the square to put the meter on. It takes over the meter.
// gamma is the curve to aim for, only used with HDR off.
func (r *Runner) Begin(key, gamma string, m meter.Meter) error {
	if r.sdr && !slices.Contains([]string{Gamma22, Gamma24, GammaSRGB}, gamma) {
		return errors.New("unknown gamma")
	}
	r.mu.Lock()
	busy, open := r.busy, r.st.Phase != Idle || r.comparing != ""
	r.mu.Unlock()
	if busy {
		return errBusy
	}
	if open {
		if err := r.Close(); err != nil {
			return err
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.busy {
		return errBusy
	}
	d, err := r.display(key)
	if err != nil {
		return err
	}
	switch {
	case r.sdr && d.HDR:
		return fmt.Errorf("HDR is on for %s. Turn it off with Windows key + Alt + B, then try again", d.Name)
	case r.sdr && d.Auto:
		return fmt.Errorf("Windows manages the colors of %s by itself. In Settings › System › Display › Color profile, turn off “Automatically manage color for apps”, then try again", d.Name)
	case !r.sdr && !d.HDR:
		return fmt.Errorf("HDR is off for %s. Turn it on with Windows key + Alt + B, then try again", d.Name)
	}
	r.closeLocked()
	r.st = State{Phase: Placing, ID: time.Now().Format("20060102-150405"), Display: d, Meter: m.Describe(), SDR: r.sdr, Options: Options{Curve: true, Colors: true}}
	if r.sdr {
		r.st.Options.Gamma = gamma
	}
	r.m = m
	if a, ok := r.sys.(adjustable); ok {
		a.Reset()
	}
	if err := r.openScreen(); err != nil {
		r.st, r.m = State{}, nil
		return err
	}
	return nil
}

// openScreen puts the square up. Call with r.mu held.
func (r *Runner) openScreen() error {
	s, err := r.sys.Open(r.st.Display.Key)
	if err != nil {
		return err
	}
	if err := s.Place(); err != nil {
		s.Close()
		return err
	}
	r.screen = s
	return nil
}

func (r *Runner) display(key string) (Display, error) {
	all, err := r.sys.Displays()
	if err != nil {
		return Display{}, err
	}
	for _, d := range all {
		if d.Key == key {
			d.dim = 1
			if d.dims() {
				d.dim = 0
				if b, err := r.sys.ReadProfile(d.Profile); err == nil {
					if p, err := ParseProfile(b); err == nil {
						d.dim = d.dimWith(p)
					}
				}
			}
			return d, nil
		}
	}
	return Display{}, errors.New("the monitor is no longer connected")
}

func (r *Runner) closeScreen() {
	r.mu.Lock()
	s := r.screen
	r.screen = nil
	r.mu.Unlock()
	if s != nil {
		s.Close()
	}
}

func (r *Runner) update(f func(*State)) {
	r.mu.Lock()
	f(&r.st)
	r.mu.Unlock()
}

// Measure reads the monitor without any correction.
func (r *Runner) Measure() error {
	return r.start([]Phase{Placing}, Measuring, func(ctx context.Context, _ State) (err error) {
		r.update(func(st *State) { st.Before, st.Notes = nil, nil })
		defer func() {
			r.closeScreen()
			if err != nil { // back to placing the meter
				r.mu.Lock()
				defer r.mu.Unlock()
				r.st.Phase, r.st.Before = Placing, nil
				if e := r.openScreen(); e != nil {
					err = errors.Join(err, e)
				}
			}
		}()
		key := r.State().Display.Key
		sci := scienceOf(r.sdr)
		if err := r.beginNeutral(ctx, key); err != nil {
			return err
		}
		d, err := r.display(key)
		if err == nil && d.dim == 0 {
			err = errors.New("Windows doesn't say how bright the screen is set. Nothing was measured. Turn HDR off and on with Windows key + Alt + B, then try again")
		}
		if err == nil {
			r.update(func(st *State) { st.Dim, st.Told = d.dim, [2]float64{} })
			if d.dims() {
				err = r.tellPeak(ctx, d)
			}
		}
		var readings []Reading
		if err == nil {
			readings, err = r.read(ctx, sci.plan(), sci.more, func(st *State, rs []Reading) { st.Before = rs })
		}
		if err == nil {
			if now, e := r.display(key); e != nil {
				err = e
			} else if math.Abs(now.dim/d.dim-1) > 0.02 {
				err = errors.New("the brightness changed while measuring, so the readings don't fit together. Keep the charger plugged in, don't change the brightness, and measure again")
			}
		}
		if e := r.endNeutral(key); e != nil && err != nil {
			return fmt.Errorf("measuring ended early (%v). %v", err, e) // not wrapped, so that it is always shown
		} else if e != nil {
			return e
		}
		if err == nil {
			if err = sci.check(readings); err != nil {
				r.saveRefused(readings, err)
			}
		}
		if err != nil {
			return err
		}
		r.update(func(st *State) { st.Phase, st.Notes = Review, sci.doubts(readings) })
		return nil
	})
}

// saveRefused keeps readings that can't be used, to find out why.
func (r *Runner) saveRefused(rs []Reading, why error) {
	st := r.State()
	if r.dir == "" {
		return
	}
	st.Before, st.Error = rs, why.Error()
	if err := writeJSON(filepath.Join(r.dir, st.ID+"-refused.json"), st); err != nil {
		log.Printf("saving the refused readings: %v", err)
	}
}

// beginNeutral switches to a profile without corrections if the one in use
// has any. Otherwise the new correction would be worked out on top of them.
func (r *Runner) beginNeutral(ctx context.Context, key string) error {
	d, err := r.display(key)
	if err != nil {
		return err
	}
	return r.neutral(ctx, d, [2]float64{})
}

// neutral is beginNeutral with the peak and full-screen white to tell Windows,
// in nits, or zeros for the ones in use.
func (r *Runner) neutral(ctx context.Context, d Display, tell [2]float64) error {
	key := d.Key
	if d.Profile == "" && !d.dims() {
		return nil
	}
	if b, err := r.sys.ReadProfile(d.Profile); err == nil {
		if p, err := ParseProfile(b); err == nil && p.Neutral() && d.dim > 0 && tell[0] == 0 {
			return nil
		}
	}
	r.mu.Lock()
	if u := r.undos[key]; u.Neutral != "" { // someone picked another profile meanwhile
		if err := r.sys.Remove(key, u.Neutral); err != nil {
			log.Print(err)
		}
	}
	r.mu.Unlock()
	p := &Profile{Min: d.Min, Peak: d.Peak, Full: math.Min(d.Full, d.Peak), Primaries: d.Primaries, Matrix: identity, SDR: r.sdr}
	if r.sdr { // Windows may not know these with HDR off
		if !(p.Full >= 50 && p.Min < p.Full/10) {
			p.Min, p.Peak, p.Full = 0.2, 250, 250
		}
		if _, err := p.Encode(time.Now()); err != nil {
			p.Primaries = srgbPrimaries
		}
	}
	if tell[0] > 0 {
		p.Peak, p.Full = tell[0], math.Min(tell[1], tell[0])
	}
	if d.dim > 0 {
		p.Min, p.Peak, p.Full = p.Min*d.dim, p.Peak*d.dim, p.Full*d.dim
	}
	r.closeScreen() // HDR may have to go off and on
	_, err := r.install(ctx, d, p, 0)
	return err
}

// endNeutral goes back to the profile from before beginNeutral.
func (r *Runner) endNeutral(key string) error {
	r.mu.Lock()
	u, ok := r.undos[key]
	r.mu.Unlock()
	if !ok || u.Neutral == "" {
		return nil
	}
	back := u.Current
	if back == "" {
		back = u.Original
	}
	now, err := r.display(key)
	if err != nil {
		return fmt.Errorf("putting your earlier color profile back: %w", err)
	}
	if theirs(now.Profile) {
		back = now.Profile // picked by hand meanwhile
	}
	lost := r.switchTo(key, back)
	if lost != nil && !errors.As(lost, new(offBut)) {
		return lost
	}
	if err := r.sys.Remove(key, u.Neutral); err != nil {
		log.Print(err) // not in use any more, so harmless
	}
	r.mu.Lock()
	u.Neutral = ""
	r.undos[key] = u
	if u.Current == "" && len(u.Ours) == 0 {
		delete(r.undos, key)
	}
	err = r.saveUndos()
	r.mu.Unlock()
	if err == nil {
		err = lost
	}
	if err == nil {
		err = r.settle(now, back)
	}
	return err
}

// theirs says whether a display's default profile is the user's own choice.
func theirs(name string) bool { return name != "" && !strings.HasPrefix(name, appPrefix) }

// offBut is returned when the app's profile is off, but something is not as it
// was before.
type offBut string

func (e offBut) Error() string { return string(e) }

// switchTo makes a profile the default. Without one ("") there is nothing to
// do: removing the app's profile leaves none. An offBut means that the profile
// is gone.
func (r *Runner) switchTo(key, name string) error {
	if name == "" {
		return nil
	}
	if err := r.sys.SetDefault(key, name); err != nil {
		if _, e := r.sys.ReadProfile(name); errors.Is(e, os.ErrNotExist) {
			return offBut(fmt.Sprintf("Your earlier color profile “%s” isn't installed any more, so the monitor has none now. You can pick one in Settings › System › Display › Color profile.", name))
		}
		return fmt.Errorf("putting your earlier color profile back: %w. Pick it yourself in Settings › System › Display › Color profile: %s", err, name)
	}
	return nil
}

// profileName is what Windows shows in its settings. peak is the brightest
// white the profile allows, 0 for the one that is only used while measuring.
func (r *Runner) profileName(display string, peak float64) string {
	clean := strings.Map(func(c rune) rune {
		if c < ' ' || c > '~' || strings.ContainsRune(`\/:*?"<>|.`, c) {
			return '-'
		}
		return c
	}, display)
	if len(clean) > 40 {
		clean = clean[:40]
	}
	prefix := hdrPrefix
	if r.sdr {
		prefix = sdrPrefix
	}
	what := "measuring"
	if peak > 0 {
		what = fmt.Sprintf("%.0f nits", peak)
	}
	// Windows remembers profiles by name, so each one gets its own.
	now := time.Now().Truncate(time.Second)
	r.mu.Lock()
	if !now.After(r.named) {
		now = r.named.Add(time.Second)
	}
	r.named = now
	r.mu.Unlock()
	return prefix + clean + " " + what + " " + now.Format("2006-01-02 150405")
}

// install has Windows use a profile, and makes sure that it does: Windows
// reports success even for a profile it ignores. What it then says about the
// monitor's brightness is the only sign, so that is always a little different
// from before. peak is the brightest white for its name, or 0 for a profile
// that is only used while measuring.
func (r *Runner) install(ctx context.Context, d Display, p *Profile, peak float64) (string, error) {
	neutral := peak == 0
	p.Peak, p.Full = math.Round(p.Peak), math.Floor(p.Full)
	p.Full = math.Min(p.Full, p.Peak)
	dim := d.dim
	if dim == 0 {
		dim = 1
	}
	if math.Abs(p.Peak-d.Peak*dim) < 2 && math.Abs(p.Full-d.Full*dim) < 2 {
		p.Full -= 3
	}
	// Some places in Windows show the description, others the file's name.
	p.Description = r.profileName(d.Name, peak)
	name := p.Description + ".icm"
	data, err := p.Encode(time.Now())
	if err != nil {
		return "", err
	}

	r.mu.Lock()
	u, known := r.undos[d.Key]
	if !known || (u.Current == "" && u.Neutral == "") || (d.Profile != u.Current && !strings.HasPrefix(d.Profile, appPrefix)) {
		// The user's own choice, possibly made since the last calibration.
		u.Original, u.Current = d.Profile, ""
	}
	u.Name = d.Name
	previous := u
	if neutral {
		u.Neutral = name
	} else {
		u.Ours = append(slices.Clone(u.Ours), name)
		u.Current = name
	}
	r.undos[d.Key] = u
	err = r.saveUndos()
	r.mu.Unlock()
	if err != nil {
		return "", fmt.Errorf("saving how to undo it, so nothing was changed: %w", err)
	}

	err = r.sys.Install(d.Key, name, data)
	if err == nil {
		err = r.waitLoaded(ctx, d, p)
	}
	if err == nil {
		return name, nil // the app's earlier profiles stay until removeOlder
	}
	// Put back what was there.
	now, e := r.display(d.Key)
	now.dim = d.dim // the new profile isn't in use
	if e == nil {
		e = r.switchTo(d.Key, d.Profile)
	}
	if e != nil {
		return "", fmt.Errorf("%v. %v", err, e) // the undo record stays, so Undo can try again
	}
	_ = r.sys.Remove(d.Key, name)
	r.mu.Lock()
	r.undos[d.Key] = previous
	if previous.Current == "" && len(previous.Ours) == 0 {
		delete(r.undos, d.Key)
	}
	_ = r.saveUndos()
	r.mu.Unlock()
	if e := r.settle(now, d.Profile); e != nil {
		return "", fmt.Errorf("%v. %v", err, e)
	}
	return "", err
}

// removeOlder takes the app's other profiles away.
func (r *Runner) removeOlder(key, keep string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	u := r.undos[key]
	left := []string{keep}
	for _, n := range u.Ours {
		if n == keep {
			continue
		}
		if err := r.sys.Remove(key, n); err != nil {
			log.Print(err)
			left = append(left, n) // Undo tries again
		}
	}
	u.Ours = left
	r.undos[key] = u
	if err := r.saveUndos(); err != nil {
		log.Print(err)
	}
}

func (r *Runner) waitLoaded(ctx context.Context, before Display, p *Profile) error {
	loaded := func() bool {
		d, err := r.display(before.Key)
		return err == nil && before.uses(p, d)
	}
	wait := func() (bool, error) {
		for end := time.Now().Add(r.LoadWait); ; {
			if loaded() {
				return true, nil
			}
			if !time.Now().Before(end) {
				return false, nil
			}
			if err := sleep(ctx, min(250*time.Millisecond, r.LoadWait/4)); err != nil {
				return false, err
			}
		}
	}
	if ok, err := wait(); ok || err != nil {
		return err
	}
	if err := r.sys.Reload(before.Key); errors.Is(err, errNoReload) {
		return errors.New("Windows didn't start using the new color profile. Switching HDR on for a moment would make it, but this monitor has no HDR. Nothing was changed. You can still calibrate the monitor with its own controls")
	} else if err != nil {
		return err
	}
	if ok, err := wait(); ok || err != nil {
		return err
	}
	says := "nothing"
	if d, err := r.display(before.Key); err == nil {
		says = fmt.Sprintf("%.0f and %.0f nits", d.Peak, d.Full)
	}
	return fmt.Errorf("Windows didn't take the color profile, so everything was put back as it was. Turn HDR off and on with Windows key + Alt + B, or restart the computer, then try again. (The profile says %.0f and %.0f nits. Windows says %s, and said %.0f and %.0f before.)", p.Peak, p.Full, says, before.Peak, before.Full)
}

func sleep(ctx context.Context, d time.Duration) error {
	select {
	case <-time.After(d):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// read shows the patches one by one and reads each. At the end of the plan,
// more (if any) says what else to read.
func (r *Runner) read(ctx context.Context, plan []Patch, more func([]Reading) []Patch, keep func(*State, []Reading)) ([]Reading, error) {
	r.mu.Lock()
	r.st.Progress, r.st.Total = 0, len(plan)
	if r.screen == nil {
		if err := r.openScreen(); err != nil {
			r.mu.Unlock()
			return nil, err
		}
	}
	w, m, settle := r.screen, r.m, r.Settle
	r.mu.Unlock()
	if m == nil {
		return nil, errors.New("the meter isn't connected any more. Start again")
	}
	var out []Reading
	for i := 0; i < len(plan); i++ {
		p := plan[i]
		r.update(func(st *State) { st.Progress, st.Patch = i, p.Name })
		if err := w.Show(p, float64(i)/float64(len(plan))); err != nil {
			return nil, err
		}
		wait := settle
		if i == 0 || p.Level < 25 {
			wait *= 2 // panels and local dimming are slowest in the dark
		}
		if err := sleep(ctx, wait); err != nil {
			return nil, err
		}
		if err := w.Check(); err != nil {
			return nil, err
		}
		got, err := m.Read(ctx)
		if err != nil && ctx.Err() == nil {
			got, err = m.Read(ctx) // once more, in case of a hiccup
		}
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, fmt.Errorf("reading the meter: %w", err)
		}
		if err := w.Check(); err != nil { // stopped or covered during the reading
			return nil, err
		}
		out = append(out, Reading{Patch: p, XYZ: got.XYZ, Raw: got.Raw, Time: time.Now()})
		r.update(func(st *State) { keep(st, slices.Clone(out)) })
		if more != nil && i == len(plan)-1 {
			plan = append(plan, more(out)...)
			r.update(func(st *State) { st.Total = len(plan) })
		}
	}
	return out, nil
}

// Apply makes the correction, has Windows use it, and measures again. If that
// comes out worse or isn't finished, what was there before is put back.
func (r *Runner) Apply(opt Options) error {
	return r.start([]Phase{Review, Done, Reverted}, Loading, func(ctx context.Context, was State) error {
		opt.Trim = [3]float64{} // by eye comes after measuring: see TrimWhite
		opt.Gamma = was.Options.Gamma
		key := was.Display.Key
		sci := scienceOf(r.sdr)
		// back shows the step from before again.
		back := func() { r.update(func(st *State) { *st = was }) }
		if err := r.endCompare(); err != nil {
			back()
			return err
		}
		c, err := sci.solve(was.Before, opt)
		if err != nil {
			back()
			return err
		}
		r.update(func(st *State) {
			st.Options, st.After, st.Notes = opt, nil, sci.doubts(st.Before)
			if c.Limited {
				st.Notes = append(st.Notes, fmt.Sprintf("The brightest neutral white the app could find is %.0f nits, so the correction stops there.", c.Peak))
			}
		})
		defer r.closeScreen()
		d, err := r.display(key)
		if err != nil {
			back()
			return err
		}
		r.mu.Lock()
		earlier := r.undos[key].Current
		r.mu.Unlock()
		if d.Profile != earlier { // not in use any more
			earlier = ""
		}
		if err := r.use(ctx, c); err != nil {
			back()
			return err
		}
		r.update(func(st *State) { st.Phase = Checking })
		after, err := r.read(ctx, sci.checkPlan(), nil, func(st *State, rs []Reading) { st.After = rs })
		var before, now Score
		if err == nil {
			before, _ = sci.evaluate(was.Before, opt)
			now, _ = sci.evaluate(after, opt)
			if !(now.Peak > before.Peak/10) {
				err = errors.New("the meter saw almost no light. Is it still flat on the square? The correction wasn't kept")
			}
		}
		if err != nil {
			// Unchecked corrections aren't left on.
			back()
			if e := r.rollBack(key, earlier); e != nil {
				return fmt.Errorf("checking the correction ended early (%v). %v", err, e) // not wrapped, so that it is always shown
			}
			return err
		}
		if !(now.Total() < before.Total()) {
			err := r.rollBack(key, earlier)
			if err != nil && !errors.As(err, new(offBut)) {
				r.update(func(st *State) { st.Phase = Done })
				return fmt.Errorf("the correction made it worse, but taking it off failed: %w", err)
			}
			r.update(func(st *State) { st.Phase, st.Profile = Reverted, "" })
			return err
		}
		r.removeOlder(key, r.State().Profile)
		r.update(func(st *State) { st.Phase = Done })
		return nil
	})
}

// rollBack takes the newest correction off again: back to the app's earlier
// one, if that was in use, or else to the user's own profile.
func (r *Runner) rollBack(key, earlier string) error {
	if earlier == "" {
		return r.Undo(key)
	}
	now, err := r.display(key)
	if err != nil {
		return err
	}
	if err := r.switchTo(key, earlier); err != nil {
		return err
	}
	r.mu.Lock()
	u := r.undos[key]
	u.Current = earlier
	r.undos[key] = u
	r.mu.Unlock()
	r.removeOlder(key, earlier)
	return r.settle(now, earlier)
}

// use installs a correction as the display's profile.
func (r *Runner) use(ctx context.Context, c *Correction) error {
	st := r.State()
	d, err := r.display(st.Display.Key)
	if err != nil {
		return err
	}
	if d.dim == 0 {
		d.dim = st.Dim
	}
	name, err := r.useAt(ctx, d, c.dimmed(st.Dim, d.dim))
	if err != nil {
		return err
	}
	if d.dims() { // what it says with this profile counts
		now, err := r.display(d.Key)
		if err != nil {
			return err
		}
		if now.dim > 0 && math.Abs(now.dim/d.dim-1) > 0.02 {
			if name, err = r.useAt(ctx, now, c.dimmed(st.Dim, now.dim)); err != nil {
				return err
			}
		}
	}
	r.update(func(st *State) { st.Profile, st.NewPeak = name, math.Round(c.Peak) })
	return nil
}

// useAt installs a correction that is made for the display's dimming.
func (r *Runner) useAt(ctx context.Context, d Display, c *Correction) (string, error) {
	st := r.State()
	p := &Profile{Min: st.Display.Min * d.dim, Peak: c.Peak, Full: c.Full, Primaries: st.Display.Primaries, Matrix: c.Matrix, Curves: c.Curves}
	if r.sdr {
		p.SDR, p.Gamma, p.Min, p.Primaries = true, c.Gamma, c.Min, c.Primaries
	}
	if p.Min >= p.Full/10 { // nonsense from the monitor
		p.Min = 0
	}
	peak := math.Round(c.Peak / d.dim)
	if d.dims() && st.Told[0] > 0 { // the screen must do the same as when it was measured
		p.Peak, p.Full = st.Told[0]*d.dim, st.Told[1]*d.dim
	}
	return r.install(ctx, d, p, peak)
}

// TrimWhite changes the white of the correction in use by eye. It isn't
// measured again: the meter would only say that white moved.
func (r *Runner) TrimWhite(trim [3]float64) error {
	return r.start([]Phase{Done}, Loading, func(ctx context.Context, _ State) error {
		defer r.update(func(st *State) { st.Phase = Done })
		if err := r.endCompare(); err != nil {
			return err
		}
		st := r.State()
		opt := st.Options
		opt.Trim = trim
		c, err := scienceOf(r.sdr).solve(st.Before, opt)
		if err != nil {
			return err
		}
		if err := r.use(ctx, c); err != nil {
			return err
		}
		r.removeOlder(st.Display.Key, r.State().Profile)
		r.update(func(st *State) { st.Options = opt })
		return nil
	})
}

// Undo puts back the profile that was in use before the app's first one, and
// removes the app's. A profile the user has picked since then stays.
func (r *Runner) Undo(key string) error {
	r.mu.Lock()
	u, ok := r.undos[key]
	r.mu.Unlock()
	if !ok {
		return errors.New("there is nothing to undo")
	}
	now, err := r.display(key)
	if err != nil {
		return err
	}
	back := u.Original
	if theirs(now.Profile) {
		back = now.Profile
	}
	var lost error
	if back != now.Profile {
		if lost = r.switchTo(key, back); lost != nil && !errors.As(lost, new(offBut)) {
			return lost
		}
	}
	var failed error
	names := u.Ours
	if u.Neutral != "" {
		names = append(slices.Clone(names), u.Neutral)
	}
	for _, n := range names {
		if err := r.sys.Remove(key, n); err != nil {
			log.Print(err)
			failed = err
		}
	}
	if (back == "" || lost != nil) && failed != nil { // then one of them may still be in use
		return failed
	}
	r.mu.Lock()
	delete(r.undos, key)
	if r.comparing == key {
		r.comparing = ""
		r.stopTimer()
	}
	err = r.saveUndos()
	r.mu.Unlock()
	switch {
	case err != nil:
		return err
	case lost != nil:
		_ = r.settle(now, "")
		return lost
	case back == now.Profile:
		return nil
	}
	return r.settle(now, back)
}

// settle makes sure that Windows uses the profile that was just made the
// default ("" for none) instead of the one in use before. As with a new one,
// the brightness values show it.
func (r *Runner) settle(before Display, name string) error {
	if before.HDR == r.sdr { // the other mode is on, so neither is in use
		return nil
	}
	var want *Profile
	if b, err := r.sys.ReadProfile(name); name != "" && err == nil {
		want, _ = ParseProfile(b)
	}
	settled := func(d Display) bool {
		if want != nil {
			return before.uses(want, d)
		}
		return d.Peak != before.Peak || d.Full != before.Full || d.Min != before.Min
	}
	for end := time.Now().Add(r.LoadWait); ; time.Sleep(r.LoadWait / 12) {
		if d, err := r.display(before.Key); err == nil && settled(d) {
			return nil
		}
		if !time.Now().Before(end) {
			break
		}
	}
	if err := r.sys.Reload(before.Key); err != nil {
		log.Print(err)
		return offBut("The color profile was switched back, but Windows may go on using the other one until you sign out or restart the computer.")
	}
	return nil
}

// UndoNow is Undo for the page: not in the middle of something, and it ends
// the calibration whose result is taken off.
func (r *Runner) UndoNow(key string) error {
	r.mu.Lock()
	if r.busy {
		r.mu.Unlock()
		return errBusy
	}
	r.busy = true
	mine := r.st.Display.Key == key
	r.mu.Unlock()
	err := r.Undo(key)
	r.mu.Lock()
	r.busy = false
	r.mu.Unlock()
	if mine && (err == nil || errors.As(err, new(offBut))) {
		_ = r.Close()
	}
	return err
}

// Stop ends what is running. Nothing is left half done.
func (r *Runner) Stop() {
	r.mu.Lock()
	cancel, done := r.cancel, r.done
	r.mu.Unlock()
	if cancel != nil {
		cancel()
		<-done
	}
}

// Close ends the calibration. A correction that is in use stays, and one that
// was off for measuring or to compare comes back.
func (r *Runner) Close() error {
	r.Stop()
	r.mu.Lock()
	key, mine := r.st.Display.Key, !r.busy
	if mine {
		r.closeLocked()
		r.busy = true // endNeutral can take a few seconds
	}
	r.mu.Unlock()
	if !mine {
		return errBusy
	}
	err := r.endCompare()
	if key != "" {
		err = errors.Join(err, r.endNeutral(key))
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.busy = false
	r.st = State{}
	return err
}

func (r *Runner) closeLocked() {
	if r.screen != nil {
		r.screen.Close()
		r.screen = nil
	}
	if r.m != nil {
		_ = r.m.Close()
		r.m = nil
	}
}
