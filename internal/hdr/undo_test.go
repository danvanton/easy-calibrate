package hdr

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/danvanton/easy-calibrate/internal/colorsci"
)

var all = Options{Curve: true, Colors: true}

// corrected leaves the demo PC with a checked correction, and returns its name.
func corrected(t *testing.T, r *Runner, s *Sim) string {
	t.Helper()
	measured(t, r, s)
	must(t, r.Apply(all))
	st := wait(t, r)
	if st.Phase != Done || st.Error != "" {
		t.Fatalf("%s %q", st.Phase, st.Error)
	}
	return st.Profile
}

// Correcting again must not cost a correction that worked.
func TestEarlierCorrectionSurvives(t *testing.T) {
	bad := func(s *Sim) { s.Panel = mat{{0.3, 0.3, 0.1}, {0.2, 0.9, 0.1}, {0, 0.1, 2}} }
	for name, test := range map[string]struct {
		again bool // measured again first
		spoil func(*Runner, *Sim)
		want  Phase
		says  string
	}{
		"clicked, after measuring again": {true, func(r *Runner, s *Sim) { r.sys = clickedSystem{s} }, Review, "clicked"},
		"clicked, corrected differently": {false, func(r *Runner, s *Sim) { r.sys = clickedSystem{s} }, Done, "clicked"},
		"worse":                          {false, func(_ *Runner, s *Sim) { s.OnShow = func(Patch) { bad(s) } }, Reverted, ""},
		"no light":                       {false, func(_ *Runner, s *Sim) { s.OnShow = func(Patch) { s.Panel, s.Black = mat{}, 0 } }, Done, "no light"},
		"ignored by Windows":             {false, func(_ *Runner, s *Sim) { s.Stubborn = true }, Done, "didn't take"},
	} {
		t.Run(name, func(t *testing.T) {
			s := NewSim()
			r := runner(t, s, t.TempDir())
			made := corrected(t, r, s)
			if test.again {
				measured(t, r, s)
			}
			results := len(r.State().After)
			test.spoil(r, s)
			must(t, r.Apply(Options{Colors: true}))
			st := wait(t, r)
			if st.Phase != test.want || !strings.Contains(st.Error, test.says) || (test.says == "") != (st.Error == "") {
				t.Errorf("%s %q", st.Phase, st.Error)
			}
			if s.current != made || len(s.profiles) != 2 || r.undos[simKey].Current != made {
				t.Errorf("in use: %s, want %s, %d profiles, record %+v", s.current, made, len(s.profiles), r.undos)
			}
			if st.Phase == Done && (len(st.After) != results || !st.Options.Curve || st.Profile != made) {
				t.Errorf("the results aren't those of the correction in use: %d, %+v", len(st.After), st.Options)
			}
			if _, err := json.Marshal(st); err != nil {
				t.Error(err)
			}
			s.Stubborn, r.sys = false, s
			s.load()
			must(t, r.UndoNow(simKey))
			onlyOriginal(t, s)
		})
	}
}

// A meter that sees nothing during the check proves nothing.
func TestNoLightInSDR(t *testing.T) {
	s := NewSDRSim()
	r := runner(t, s, "")
	must(t, r.Begin(simKey, Gamma22, SimMeter{Sim: s}))
	must(t, r.Measure())
	wait(t, r)
	s.OnShow = func(Patch) { s.Panel, s.Black = mat{}, 0 }
	must(t, r.Apply(all))
	st := wait(t, r)
	if _, err := json.Marshal(st); err != nil || st.Phase != Review || !strings.Contains(st.Error, "no light") || s.current != "" {
		t.Errorf("%s %q, %v, in use %q", st.Phase, st.Error, err, s.current)
	}
}

// Windows may go on using a profile that isn't the default any more.
func TestUndoIsReallyLoaded(t *testing.T) {
	s := NewSim()
	s.NeedsReload = true
	r := runner(t, s, "")
	measured(t, r, s)
	if !s.loaded.Neutral() || s.loaded.Peak != 980 {
		t.Errorf("after measuring: %+v", s.loaded.Peak)
	}
	corrected(t, r, s)
	must(t, r.UndoNow(simKey))
	if s.loaded == nil || !s.loaded.Neutral() || s.loaded.Peak != 980 {
		t.Error("the correction is still loaded")
	}
}

func TestUndoWithoutTheOriginal(t *testing.T) {
	s := NewSim()
	r := runner(t, s, t.TempDir())
	corrected(t, r, s)
	delete(s.profiles, SimOriginal)
	if err := r.UndoNow(simKey); err == nil || !strings.Contains(err.Error(), "isn't installed any more") {
		t.Errorf("said %v", err)
	}
	if s.current != "" || len(s.profiles) != 0 || len(r.Installed()) != 0 || r.State().Phase != Idle {
		t.Errorf("left: %q, %d profiles, %+v", s.current, len(s.profiles), r.Installed())
	}
}

func TestUndoKeepsTheUsersChoice(t *testing.T) {
	s := NewSim()
	r := runner(t, s, t.TempDir())
	corrected(t, r, s)
	s.profiles["Mine.icm"] = s.profiles[SimOriginal]
	must(t, s.SetDefault(simKey, "Mine.icm"))
	must(t, r.UndoNow(simKey))
	if s.current != "Mine.icm" || len(s.profiles) != 2 || len(r.Installed()) != 0 {
		t.Errorf("in use %q, %d profiles, %+v", s.current, len(s.profiles), r.Installed())
	}
}

// A monitor can be a little brighter where it jumps than at full white.
func TestKneeBrighterThanWhite(t *testing.T) {
	var rs []Reading
	for _, p := range Plan() {
		if p.Kind == Gray {
			y := colorsci.PQToNits(float64(p.RGB[0]) / maxCode)
			if y > 800 {
				y = 750
			}
			rs = append(rs, Reading{Patch: p, XYZ: colorsci.D65(y)})
		}
	}
	a, b, ok := knee(rs)
	if !ok {
		t.Fatal("no knee")
	}
	p := gray(77)
	rs = append(rs, Reading{Patch: p, XYZ: colorsci.D65(790)})
	if a2, b2, ok := knee(rs); !ok || a2 != a || b2 != b {
		t.Errorf("%v %v %v, was %v %v", a2, b2, ok, a, b)
	}
}
