package hdr

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// The optional steps before measuring in HDR: compare the monitor's HDR modes,
// say which settings can be changed in the one to use, and get those right one
// by one. They need the same as measuring: the app's own correction, or any
// other, is off from the first reading until the monitor is measured or the
// calibration is closed.

const (
	Modes   Phase = "modes" // comparing HDR modes
	Opening Phase = "open"  // saying what can be changed
	Tuning  Phase = "tune"  // one setting after another
	Trying  Phase = "try"   // reading, for one of those
)

// guidePhases are those that wait for the user.
var guidePhases = []Phase{Modes, Opening, Tuning}

// Guide is how far those steps are. Nobody changes one that is in a State:
// see editGuide.
type Guide struct {
	Mode     string   `json:"mode"` // chosen, "" if it wasn't named
	Modes    []Try    `json:"modes,omitempty"`
	Brighter string   `json:"brighter,omitempty"` // a mode that isn't the closest, but a lot brighter
	Open     []string `json:"open,omitempty"`
	Tasks    []Task   `json:"tasks,omitempty"`
	At       int      `json:"at"` // in Tasks
	Done     bool     `json:"done,omitempty"`
	Now      string   `json:"now,omitempty"` // being read: "HDR_Game", "Brightness 70"
	Kept     []Kept   `json:"kept,omitempty"`
	// Demo is what the pretend monitor is set to.
	Demo map[string]string `json:"demo,omitempty"`
}

// Kept is a setting as it ended up.
type Kept struct {
	Name  string `json:"name"`
	Value string `json:"value"`
	Was   string `json:"was,omitempty"` // if it was something else
}

func (g *Guide) clone() *Guide {
	if g == nil {
		return nil
	}
	c := *g
	c.Modes, c.Tasks = slices.Clone(g.Modes), slices.Clone(g.Tasks)
	for i := range c.Tasks {
		c.Tasks[i].Tries = slices.Clone(c.Tasks[i].Tries)
	}
	return &c
}

// WithoutReadings is a copy for the page, which only needs the scores.
func (g *Guide) WithoutReadings() *Guide {
	c := g.clone()
	if c == nil {
		return nil
	}
	for i := range c.Modes {
		c.Modes[i].Readings = nil
	}
	for _, t := range c.Tasks {
		for i := range t.Tries {
			t.Tries[i].Readings = nil
		}
	}
	return c
}

// kept lists the settings as they ended up, to leave them that way.
func (g *Guide) kept() []Kept {
	var out []Kept
	if g.Mode != "" {
		out = append(out, Kept{Name: "HDR mode", Value: g.Mode})
	}
	for _, t := range g.Tasks {
		if len(t.Tries) == 0 {
			continue
		}
		if t.Kind == OpenTemp {
			out = append(out, Kept{Name: "Color temperature", Value: t.Choice})
			continue
		}
		for _, c := range t.Controls {
			k := Kept{Name: c, Value: number(t.Next[c])}
			if was := number(t.Tries[0].Values[c]); was != k.Value {
				k.Was = was
			}
			out = append(out, k)
		}
	}
	return out
}

func number(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

// adjustable is a pretend monitor, which can't be changed by hand.
type adjustable interface {
	Adjust(setting, value string)
	Settings() map[string]string
	Reset()
}

func (r *Runner) adjust(setting, value string) {
	if a, ok := r.sys.(adjustable); ok && value != "" {
		a.Adjust(setting, value)
	}
}

// demoSettings is for Guide.Demo.
func (r *Runner) demoSettings() map[string]string {
	if a, ok := r.sys.(adjustable); ok {
		return a.Settings()
	}
	return nil
}

// editGuide changes a copy of the guide and puts that in the state. Call with
// r.mu held.
func (r *Runner) editGuide(f func(*Guide)) {
	g := r.st.Guide.clone()
	if g == nil {
		g = &Guide{}
	}
	f(g)
	g.Demo = r.demoSettings()
	r.st.Guide = g
}

// OfferGuide makes these steps the first ones, before the meter is used.
func (r *Runner) OfferGuide() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.sdr && !r.busy && r.st.Phase == Placing {
		r.editGuide(func(*Guide) {})
	}
}

// StartGuide begins the steps, with the meter on the square.
func (r *Runner) StartGuide() error {
	if r.sdr {
		return errors.New("these steps are only for HDR")
	}
	return r.start([]Phase{Placing}, Trying, func(ctx context.Context, was State) error {
		err := r.beginNeutral(ctx, was.Display.Key)
		r.mu.Lock()
		defer r.mu.Unlock()
		r.st.Phase = Modes
		r.editGuide(func(g *Guide) { *g = Guide{} })
		if err == nil && r.screen == nil { // closed if Windows had to switch profiles
			err = r.openScreen()
		}
		if err != nil {
			r.st.Phase = Placing
		}
		return err
	})
}

// try reads a short plan and has keep make something of it. Then it goes back
// to the step it came from, with the square up so that the meter stays put.
func (r *Runner) try(from Phase, what string, plan func(State) []Patch, set func(), keep func(*Guide, Try)) error {
	return r.start([]Phase{from}, Trying, func(ctx context.Context, was State) (err error) {
		r.mu.Lock()
		r.st.Progress, r.st.Total = 0, 0
		r.editGuide(func(g *Guide) { g.Now = what })
		r.mu.Unlock()
		defer func() {
			r.closeScreen()
			r.mu.Lock()
			defer r.mu.Unlock()
			r.st.Phase = from
			if e := r.openScreen(); e != nil {
				err = errors.Join(err, e)
			}
		}()
		// The mode may have been changed in a way that Windows noticed.
		d, err := r.display(was.Display.Key)
		if err != nil {
			return err
		}
		if !d.HDR {
			return fmt.Errorf("HDR is off for %s now. Turn it on with Windows key + Alt + B, then try again", d.Name)
		}
		if err := r.beginNeutral(ctx, d.Key); err != nil {
			return err
		}
		set()
		r.closeScreen() // a new one, in case the screen changed with the mode
		rs, err := r.read(ctx, plan(was), nil, func(*State, []Reading) {})
		if err != nil {
			return err
		}
		t, err := newTry(rs)
		if err != nil {
			return err
		}
		r.mu.Lock()
		r.editGuide(func(g *Guide) { keep(g, t) })
		r.mu.Unlock()
		return nil
	})
}

// again replaces an earlier try of the same choice.
func replaceTry(tries []Try, t Try) []Try {
	return append(slices.DeleteFunc(tries, func(o Try) bool { return strings.EqualFold(o.Name, t.Name) }), t)
}

// cleanName is a name as it was typed, or an error if there is none.
func cleanName(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", errors.New("type the name that the monitor's menu shows")
	}
	if len(s) > 60 {
		return "", errors.New("that name is too long")
	}
	return s, nil
}

const modeSetting = "HDR mode"

// TryMode measures the HDR mode the monitor is in now.
func (r *Runner) TryMode(name string) error {
	name, err := cleanName(name)
	if err != nil {
		return err
	}
	return r.try(Modes, name, func(State) []Patch { return modePlan() }, func() { r.adjust(modeSetting, name) }, func(g *Guide, t Try) {
		t.Name = name
		g.Modes = replaceTry(g.Modes, t)
		g.Brighter = brighterMode(g.Modes, closestMode(g.Modes))
	})
}

// step makes a change that needs no readings.
func (r *Runner) step(from []Phase, f func(*State, *Guide) error) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.busy {
		return errBusy
	}
	if !slices.Contains(from, r.st.Phase) || r.st.Guide == nil {
		return errors.New("that isn't the next step. Reload the page")
	}
	st, g := r.st, r.st.Guide.clone()
	if err := f(&st, g); err != nil {
		return err
	}
	st.Error, g.Demo = "", r.demoSettings()
	st.Guide = g
	r.st = st
	return nil
}

// UseMode picks the mode to go on with, "" for the one it is in.
func (r *Runner) UseMode(name string) error {
	return r.step([]Phase{Modes}, func(st *State, g *Guide) error {
		name = strings.TrimSpace(name)
		if len(name) > 60 {
			return errors.New("that name is too long")
		}
		if !strings.EqualFold(name, g.Mode) {
			g.Open, g.Tasks = nil, nil // what is open depends on the mode
		}
		g.Mode, g.Done = name, false
		r.adjust(modeSetting, name)
		st.Phase = Opening
		return nil
	})
}

// SetOpen takes which settings can be changed in this mode.
func (r *Runner) SetOpen(open []string) error {
	return r.step([]Phase{Opening}, func(st *State, g *Guide) error {
		for _, o := range open {
			if !slices.Contains(taskOrder, o) {
				return errors.New("unknown setting")
			}
		}
		if !slices.Equal(open, g.Open) || len(g.Tasks) == 0 {
			g.Open, g.Tasks = open, newTasks(open)
		}
		g.At = 0
		st.Phase = Tuning
		g.finish(st)
		return nil
	})
}

// finish goes back to the square if there is nothing left to do.
func (g *Guide) finish(st *State) {
	if g.At >= len(g.Tasks) {
		g.At, g.Done, g.Kept = len(g.Tasks), true, g.kept()
		st.Phase = Placing
	}
}

// task is the setting at this place, if the page and the app agree on it.
func (g *Guide) task(at int) (*Task, error) {
	if at != g.At || at < 0 || at >= len(g.Tasks) {
		return nil, errors.New("that isn't the next step. Reload the page")
	}
	return &g.Tasks[at], nil
}

// panel is what the monitor's red, green and blue look like in the chosen mode.
func (g *Guide) panel() mat {
	for _, m := range g.Modes {
		if g.Mode != "" && strings.EqualFold(m.Name, g.Mode) {
			if p, err := panelOf(m.Readings); err == nil {
				return p
			}
		}
	}
	return to2020
}

// TryValues measures after a change: of values by control, or of a choice by
// name. top is the highest value the controls go to.
func (r *Runner) TryValues(at int, values map[string]float64, choice string, top float64) error {
	g := r.State().Guide
	if g == nil {
		return errors.New("that isn't the next step. Reload the page")
	}
	t, err := g.task(at)
	if err != nil {
		return err
	}
	now := Try{}
	what := ""
	switch {
	case t.Kind == OpenTemp:
		if now.Name, err = cleanName(choice); err != nil {
			return err
		}
		what = now.Name
	case len(t.Controls) == 0:
		return errors.New("there is nothing to measure here")
	default:
		if !(top >= 5 && top <= 10000) {
			return errors.New("enter the highest value the monitor's menu goes to, such as 100")
		}
		now.Values = map[string]float64{}
		var words []string
		for _, c := range t.Controls {
			v, ok := values[c]
			if !ok || !(v >= 0 && v <= top) {
				return fmt.Errorf("enter what the monitor shows for %s, from 0 to %g", c, top)
			}
			now.Values[c] = v
			words = append(words, c+" "+number(v))
		}
		what = strings.Join(words, ", ")
	}
	return r.try(Tuning, what, func(State) []Patch { return t.plan() }, func() {
		r.adjust("Color temperature", now.Name)
		for c, v := range now.Values {
			r.adjust(c, number(v))
		}
	}, func(g *Guide, y Try) {
		y.Name, y.Values = now.Name, now.Values
		t := &g.Tasks[at]
		if t.Kind == OpenTemp {
			t.Tries = replaceTry(t.Tries, y)
		} else {
			t.Tries = append(t.Tries, y)
		}
		t.Top = top
		t.judge(g.panel())
	})
}

// SettleTask ends the changes to one setting with the best so far.
func (r *Runner) SettleTask(at int) error {
	return r.step([]Phase{Tuning}, func(_ *State, g *Guide) error {
		t, err := g.task(at)
		if err != nil {
			return err
		}
		if len(t.Tries) == 0 || t.Kind == OpenTemp {
			return errors.New("nothing was measured yet")
		}
		t.settle(t.best(), "This was the best so far.")
		return nil
	})
}

// NextTask goes on, once the setting is how it should stay. choice is the
// color temperature to keep.
func (r *Runner) NextTask(at int, choice string) error {
	return r.step([]Phase{Tuning}, func(st *State, g *Guide) error {
		t, err := g.task(at)
		if err != nil {
			return err
		}
		if len(t.Tries) > 0 {
			if t.Kind == OpenTemp {
				if i := slices.IndexFunc(t.Tries, func(y Try) bool { return y.Name == choice }); i < 0 {
					return errors.New("that choice wasn't measured")
				}
				t.Choice = choice
				r.adjust("Color temperature", choice)
			} else if !t.Settled {
				return errors.New("that isn't the next step. Reload the page")
			}
			for c, v := range t.Next {
				r.adjust(c, number(v))
			}
		}
		g.At++
		g.finish(st)
		return nil
	})
}

// BackGuide goes back one step. What was measured stays.
func (r *Runner) BackGuide() error {
	return r.step([]Phase{Placing, Opening, Tuning}, func(st *State, g *Guide) error {
		switch {
		case st.Phase == Opening:
			st.Phase = Modes
		case st.Phase == Placing && !g.Done:
			return errors.New("that isn't the next step. Reload the page")
		case g.At > 0:
			g.At--
			st.Phase = Tuning
		default:
			st.Phase = Opening
		}
		g.Done, g.Kept = false, nil
		return nil
	})
}
