package hdr

import (
	"math"
	"slices"
	"strings"
	"testing"
	"time"
)

func isOn(t *testing.T, r *Runner, s *Sim, made string, on bool) {
	t.Helper()
	if got := s.loaded != nil && !s.loaded.Neutral(); got != on || (s.current == made) != on {
		t.Errorf("correction on: %v, want %v (in use: %s)", got, on, s.current)
	}
	if on && (len(r.undos) != 1 || r.undos[simKey].Neutral != "" || r.undos[simKey].Current != made || r.comparing != "" || r.compareEnds != nil) {
		t.Errorf("left over: %+v, comparing %q", r.undos, r.comparing)
	}
}

func TestCompare(t *testing.T) {
	for name, set := range map[string]func(*Sim){
		"monitor":      func(*Sim) {},
		"needs reload": func(s *Sim) { s.NeedsReload = true },
		"laptop":       func(s *Sim) { s.Dim = 0.64 },
		// The peak in the profile changes the picture, so it must be the same.
		"laptop that spreads": func(s *Sim) { s.Dim, s.Spreads = 0.64, true },
	} {
		t.Run(name, func(t *testing.T) {
			s := NewSim()
			set(s)
			s.Noise = 0
			r := runner(t, s, t.TempDir())
			made := corrected(t, r, s)
			bare := r.State().Before[slices.IndexFunc(r.State().Before, func(x Reading) bool { return x.Patch.Name == "80% gray" })].XYZ
			for range 2 { // from the results page, and after Keep it
				_ = simScreen{s}.Show(gray(80), 0)
				fixed := s.XYZ()
				for range 2 {
					must(t, r.Compare(simKey, true))
					must(t, r.Compare(simKey, true)) // twice is fine
					isOn(t, r, s, made, false)
					if got := s.XYZ(); math.Abs(got.X/bare.X-1) > 0.01 || math.Abs(got.Y/bare.Y-1) > 0.01 || math.Abs(got.Z/bare.Z-1) > 0.01 {
						t.Errorf("before looks like %v, was %v", got, bare)
					}
					must(t, r.Compare(simKey, false))
					must(t, r.Compare(simKey, false))
					isOn(t, r, s, made, true)
					if s.XYZ() != fixed {
						t.Errorf("after looks like %v, was %v", s.XYZ(), fixed)
					}
				}
				must(t, r.Close())
			}
			must(t, r.UndoNow(simKey))
			onlyOriginal(t, s)
		})
	}
}

// However it ends, the correction is on again, or off for good if asked.
func TestCompareAlwaysEnds(t *testing.T) {
	for name, test := range map[string]struct {
		end  func(*testing.T, *Runner, *Sim) *Runner
		gone bool // the correction isn't the one in use any more
	}{
		"quit": {func(t *testing.T, r *Runner, _ *Sim) *Runner { must(t, r.Close()); return r }, false},
		"quit, no results open": {func(t *testing.T, r *Runner, _ *Sim) *Runner {
			must(t, r.Close())
			must(t, r.Compare(simKey, true))
			must(t, r.Close())
			return r
		}, false},
		"crash": {func(t *testing.T, r *Runner, s *Sim) *Runner {
			n := runner(t, s, r.dir)
			n.Recover()
			return n
		}, false},
		"forgotten": {func(t *testing.T, r *Runner, _ *Sim) *Runner {
			must(t, r.Compare(simKey, false))
			r.CompareFor = time.Millisecond
			must(t, r.Compare(simKey, true))
			for range 500 {
				time.Sleep(2 * time.Millisecond)
				r.mu.Lock()
				on := r.comparing == "" && !r.busy
				r.mu.Unlock()
				if on {
					break
				}
			}
			return r
		}, false},
		"another calibration": {func(t *testing.T, r *Runner, s *Sim) *Runner {
			must(t, r.Begin(simKey, Gamma22, SimMeter{Sim: s}))
			if err := r.Compare(simKey, true); err == nil {
				t.Error("compared in the middle of a calibration")
			}
			return r
		}, false},
		"correct differently, stopped": {func(t *testing.T, r *Runner, s *Sim) *Runner {
			r.sys = clickedSystem{s}
			must(t, r.Apply(Options{Colors: true}))
			wait(t, r)
			return r
		}, false},
		"white by eye": {func(t *testing.T, r *Runner, _ *Sim) *Runner {
			must(t, r.TrimWhite([3]float64{0, 0, -5}))
			if st := wait(t, r); st.Error != "" || st.Options.Trim[2] != -5 {
				t.Errorf("%+v", st)
			}
			return r
		}, true},
		"take it off": {func(t *testing.T, r *Runner, s *Sim) *Runner {
			must(t, r.UndoNow(simKey))
			onlyOriginal(t, s)
			if r.comparing != "" || r.compareEnds != nil {
				t.Error("still comparing")
			}
			return r
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			s := NewSim()
			r := runner(t, s, t.TempDir())
			made := corrected(t, r, s)
			must(t, r.Compare(simKey, true))
			r = test.end(t, r, s)
			if !test.gone {
				isOn(t, r, s, made, true)
			}
			if name == "white by eye" {
				isOn(t, r, s, r.State().Profile, true)
			}
		})
	}
}

func TestCompareRefusals(t *testing.T) {
	s := NewSim()
	r := runner(t, s, "")
	if err := r.Compare(simKey, true); err == nil {
		t.Error("compared without a correction")
	}
	made := corrected(t, r, s)

	s.Stubborn = true // Windows ignores the switch
	if err := r.Compare(simKey, true); err == nil || !strings.Contains(err.Error(), "didn't take") {
		t.Errorf("said %v", err)
	}
	s.Stubborn = false
	s.load()
	isOn(t, r, s, made, true)

	must(t, r.Compare(simKey, true))
	s.Stubborn = true // and now the way back
	s.load()
	if err := r.Compare(simKey, false); err == nil || !strings.Contains(err.Error(), "doesn't seem to use it") {
		t.Errorf("said %v", err)
	}
	s.Stubborn = false
	s.load()
	isOn(t, r, s, made, true)

	must(t, r.Compare(simKey, true))
	s.profiles["Mine.icm"] = s.profiles[SimOriginal]
	must(t, s.SetDefault(simKey, "Mine.icm"))
	if err := r.Compare(simKey, false); err == nil || !strings.Contains(err.Error(), "Mine.icm") || s.current != "Mine.icm" {
		t.Errorf("said %v, in use %s", err, s.current)
	}
	if err := r.Compare(simKey, true); err == nil || s.current != "Mine.icm" {
		t.Errorf("replaced the user's choice: %v, %s", err, s.current)
	}
}

// Leaving while Windows is still switching cuts that short.
func TestCompareLeftMeanwhile(t *testing.T) {
	s := NewSim()
	r := runner(t, s, "")
	made := corrected(t, r, s)
	s.NeedsReload, r.LoadWait = true, 10*time.Second
	off := make(chan error)
	go func() { off <- r.Compare(simKey, true) }()
	for {
		r.mu.Lock()
		busy := r.undos[simKey].Neutral != ""
		r.mu.Unlock()
		if busy {
			break
		}
		time.Sleep(time.Millisecond)
	}
	start := time.Now()
	must(t, r.Compare(simKey, false))
	if err := <-off; err == nil || time.Since(start) > 5*time.Second {
		t.Errorf("%v after %v", err, time.Since(start))
	}
	isOn(t, r, s, made, true)
}

func TestCompareSDR(t *testing.T) {
	s := NewSDRSim()
	r := runner(t, s, "")
	must(t, r.Begin(simKey, Gamma22, SimMeter{Sim: s}))
	must(t, r.Measure())
	wait(t, r)
	must(t, r.Apply(all))
	made := wait(t, r).Profile
	must(t, r.Compare(simKey, true))
	isOn(t, r, s, made, false)
	must(t, r.Compare(simKey, false))
	isOn(t, r, s, made, true)
	s.sdr = false // HDR was switched on
	if err := r.Compare(simKey, true); err == nil || !strings.Contains(err.Error(), "HDR is on") {
		t.Errorf("said %v", err)
	}
}
