package hdr

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func runner(t *testing.T, s *Sim, dir string) *Runner {
	t.Helper()
	r := NewRunner(s, s.sdr, dir)
	r.Settle, r.LoadWait = 0, 4*time.Millisecond
	return r
}

// wait lets the work in progress finish and returns the state after it.
func wait(t *testing.T, r *Runner) State {
	t.Helper()
	r.mu.Lock()
	done := r.done
	r.mu.Unlock()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("never finished")
	}
	return r.State()
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func measured(t *testing.T, r *Runner, s *Sim) {
	t.Helper()
	must(t, r.Begin(simKey, Gamma22, SimMeter{Sim: s}))
	must(t, r.Measure())
	if st := wait(t, r); st.Phase != Review || st.Error != "" || len(st.Before) < len(Plan()) {
		t.Fatalf("after measuring: %s %q, %d readings", st.Phase, st.Error, len(st.Before))
	}
}

func onlyOriginal(t *testing.T, s *Sim) {
	t.Helper()
	if s.current != SimOriginal || len(s.profiles) != 1 || s.loaded == nil || !s.loaded.Neutral() {
		t.Errorf("not as it was: %s of %d profiles", s.current, len(s.profiles))
	}
}

func TestRun(t *testing.T) {
	s, dir := NewSim(), t.TempDir()
	s.NeedsReload = true
	r := runner(t, s, dir)
	measured(t, r, s)
	onlyOriginal(t, s)
	must(t, r.Apply(Options{Curve: true, Colors: true}))
	st := wait(t, r)
	if st.Phase != Done || st.Error != "" || st.AfterScore.Total() > st.BeforeScore.Total()/3 {
		t.Fatalf("%s %q %+v", st.Phase, st.Error, st.AfterScore)
	}
	if s.current != st.Profile || !strings.HasPrefix(st.Profile, appPrefix) || len(s.profiles) != 2 {
		t.Errorf("in use: %s, made %s, %d profiles", s.current, st.Profile, len(s.profiles))
	}
	first := st.Profile
	if !strings.Contains(first, fmt.Sprintf(" %.0f nits ", st.NewPeak)) {
		t.Errorf("no peak of %v nits in %q", st.NewPeak, first)
	}

	// White by eye replaces the profile without measuring again.
	must(t, r.TrimWhite([3]float64{0, 0, -5}))
	if st = wait(t, r); st.Phase != Done || st.Profile == first || s.current != st.Profile || len(s.profiles) != 2 || st.Options.Trim[2] != -5 {
		t.Errorf("after the trim: %+v, %d profiles", st.Options, len(s.profiles))
	}

	// Calibrating again measures the monitor itself, not the correction.
	r = runner(t, s, dir)
	if in := r.Installed(); len(in) != 1 || in[0].Original != SimOriginal {
		t.Errorf("forgot what was there: %+v", in)
	}
	measured(t, r, s)
	if b := r.State().BeforeScore; math.Abs(b.GrayAvg-st.BeforeScore.GrayAvg) > 0.3 {
		t.Errorf("measured with the old correction on: %+v", b)
	}
	if s.current != st.Profile || len(s.profiles) != 2 {
		t.Errorf("the correction didn't come back: %s", s.current)
	}
	must(t, r.UndoNow(simKey))
	onlyOriginal(t, s)
	if len(r.Installed()) != 0 || runner(t, s, dir).Undo(simKey) == nil {
		t.Error("something is left to undo")
	}
}

func TestWorseIsTakenOff(t *testing.T) {
	s := NewSim()
	r := runner(t, s, t.TempDir())
	measured(t, r, s)
	s.OnShow = func(Patch) { s.Panel = mat{{0.3, 0.3, 0.1}, {0.2, 0.9, 0.1}, {0, 0.1, 2}} } // everything changed
	must(t, r.Apply(Options{Curve: true, Colors: true}))
	if st := wait(t, r); st.Phase != Reverted || st.AfterScore == nil || st.Error != "" {
		t.Errorf("%s %q", st.Phase, st.Error)
	}
	onlyOriginal(t, s)
}

// Windows can ignore a profile without saying so.
func TestIgnoredProfile(t *testing.T) {
	s := NewSim()
	r := runner(t, s, t.TempDir())
	measured(t, r, s)
	s.Stubborn = true
	must(t, r.Apply(Options{Curve: true, Colors: true}))
	if st := wait(t, r); st.Phase != Review || !strings.Contains(st.Error, "didn't take") {
		t.Errorf("%s %q", st.Phase, st.Error)
	}
	s.Stubborn = false
	s.load()
	onlyOriginal(t, s)
}

func TestStopAndRecover(t *testing.T) {
	s, dir := NewSim(), t.TempDir()
	r := runner(t, s, dir)
	measured(t, r, s)
	must(t, r.Apply(Options{Curve: true, Colors: true}))
	made := wait(t, r).Profile

	// Stopped halfway through measuring again: the correction comes back.
	must(t, r.Begin(simKey, Gamma22, SimMeter{Sim: s}))
	half := make(chan bool)
	s.OnShow = func(p Patch) {
		if p.Level == 40 {
			half <- true
			<-half
		}
	}
	must(t, r.Measure())
	<-half
	if s.current == made || !s.loaded.Neutral() {
		t.Error("measuring with a correction on")
	}
	if r.Measure() == nil || r.UndoNow(simKey) == nil {
		t.Error("two things at once")
	}
	// What a crash here leaves behind is cleaned up by the next start.
	crashed := runner(t, s, dir)
	crashed.Recover()
	if s.current != made {
		t.Errorf("after a crash: %s", s.current)
	}
	s.OnShow = nil
	r.mu.Lock()
	r.cancel()
	r.mu.Unlock()
	half <- true
	if st := wait(t, r); st.Phase != Placing || st.Error != "" {
		t.Errorf("%s %q", st.Phase, st.Error)
	}
	r.Close()
	if s.current != made {
		t.Errorf("after stopping: %s", s.current)
	}
	must(t, crashed.Undo(simKey))
	onlyOriginal(t, s)
}

// If the card applies the matrix the other way round, the check catches it.
func TestTransposedMatrix(t *testing.T) {
	s := NewSim()
	s.Transposed = true
	s.Panel = to2020.mul(mat{{0.8, 0.15, 0.05}, {0.02, 0.9, 0.03}, {0, 0.1, 1.2}})
	r := runner(t, s, t.TempDir())
	measured(t, r, s)
	must(t, r.Apply(Options{Curve: true, Colors: true}))
	if st := wait(t, r); st.Phase != Reverted {
		t.Errorf("%s %+v, was %+v", st.Phase, st.AfterScore, st.BeforeScore)
	}
	onlyOriginal(t, s)
}

func TestRefusedReadingsAreKept(t *testing.T) {
	s, dir := NewSim(), t.TempDir()
	s.Panel = s.Panel.scaleCols(vec{0.2, 0.2, 0.2}) // as if the meter hangs beside the square
	r := runner(t, s, dir)
	must(t, r.Begin(simKey, Gamma22, SimMeter{Sim: s}))
	must(t, r.Measure())
	if st := wait(t, r); st.Phase != Placing || st.Error == "" {
		t.Fatalf("not refused: %s %q", st.Phase, st.Error)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*-refused.json"))
	if len(files) != 1 {
		t.Fatalf("kept %v", files)
	}
	b, err := os.ReadFile(files[0])
	must(t, err)
	var st State
	must(t, json.Unmarshal(b, &st))
	if len(st.Before) < len(Plan()) || st.Error == "" {
		t.Errorf("%d readings, error %q", len(st.Before), st.Error)
	}
	onlyOriginal(t, s)
}

// The page asks for the state right after starting a step, and only asks again
// if something is going on.
func TestStepsShowAtOnce(t *testing.T) {
	s := NewSim()
	r := runner(t, s, "")
	must(t, r.Begin(simKey, Gamma22, SimMeter{Sim: s}))
	for _, step := range []struct {
		do   func() error
		want Phase
	}{
		{r.Measure, Review},
		{func() error { return r.Apply(Options{Curve: true, Colors: true}) }, Done},
		{func() error { return r.TrimWhite([3]float64{0, 0, -2}) }, Done},
	} {
		before := r.State().Phase
		release := make(chan struct{})
		s.OnShow = func(Patch) { <-release }
		must(t, step.do())
		if st := r.State(); st.Phase == before || !st.Busy {
			t.Errorf("after %s: %s, busy %v", before, st.Phase, st.Busy)
		}
		close(release)
		if st := wait(t, r); st.Phase != step.want || st.Busy || st.Error != "" {
			t.Errorf("then %s, busy %v, error %q", st.Phase, st.Busy, st.Error)
		}
	}
}

type clicked struct{ Screen }

func (clicked) Check() error { return ErrStopped }

type clickedSystem struct{ *Sim }

func (c clickedSystem) Open(key string) (Screen, error) {
	s, err := c.Sim.Open(key)
	return clicked{s}, err
}

func TestClickDuringTheCheckSaysSo(t *testing.T) {
	s := NewSim()
	r := runner(t, s, "")
	measured(t, r, s)
	r.sys = clickedSystem{s}
	must(t, r.Apply(Options{Curve: true, Colors: true}))
	if st := wait(t, r); st.Phase != Review || !strings.Contains(st.Error, "clicked") || st.Profile != "" {
		t.Errorf("%s, error %q, profile %q", st.Phase, st.Error, st.Profile)
	}
	onlyOriginal(t, s)
}
