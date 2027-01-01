package hdr

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/danvanton/easy-calibrate/internal/colorsci"
)

// guided begins the steps on a monitor that has a correction already, if
// corrected is set.
func guided(t *testing.T, s *Sim, dir string, corrected bool) (*Runner, string) {
	t.Helper()
	r := runner(t, s, dir)
	made := SimOriginal
	if corrected {
		measured(t, r, s)
		must(t, r.Apply(Options{Curve: true, Colors: true}))
		made = wait(t, r).Profile
	}
	must(t, r.Begin(simKey, "", SimMeter{Sim: s}))
	must(t, r.StartGuide())
	if st := wait(t, r); st.Phase != Modes || st.Error != "" {
		t.Fatalf("%s %q", st.Phase, st.Error)
	}
	return r, made
}

func tryMode(t *testing.T, r *Runner, name string) State {
	t.Helper()
	must(t, r.TryMode(name))
	st := wait(t, r)
	if st.Phase != Modes || st.Error != "" {
		t.Fatalf("%s: %s %q", name, st.Phase, st.Error)
	}
	return st
}

// follow does what the app asks for one setting until it is settled.
func follow(t *testing.T, r *Runner, at int, values map[string]float64) Task {
	t.Helper()
	for range maxTries + 1 {
		must(t, r.TryValues(at, values, "", 100))
		st := wait(t, r)
		if st.Phase != Tuning || st.Error != "" {
			t.Fatalf("%s %q", st.Phase, st.Error)
		}
		task := st.Guide.Tasks[at]
		if task.Settled {
			return task
		}
		values = task.Next
	}
	t.Fatal("never settled")
	return Task{}
}

func TestGuided(t *testing.T) {
	s, dir := NewSim(), t.TempDir()
	r, made := guided(t, s, dir, true)
	if s.current == made || !s.loaded.Neutral() {
		t.Fatal("comparing with the correction on")
	}
	tryMode(t, r, "HDR_Movie")
	tryMode(t, r, "HDR_Game")
	g := tryMode(t, r, "HDR 1000").Guide
	if g.Modes[2].Best != true || g.Modes[0].Best || g.Modes[1].Best {
		t.Errorf("closest: %+v", g.Modes)
	}
	if g = tryMode(t, r, "hdr_game").Guide; len(g.Modes) != 3 {
		t.Errorf("the same mode twice: %d", len(g.Modes))
	}
	if r.SetOpen(nil) == nil || r.NextTask(0, "") == nil {
		t.Error("took a step out of order")
	}
	must(t, r.UseMode("HDR_Movie")) // to have something to do
	must(t, r.SetOpen([]string{OpenRGB, OpenBrightness, OpenExtras, OpenTemp}))
	g = r.State().Guide
	if len(g.Tasks) != 3 || g.Tasks[0].Kind != OpenExtras || g.Tasks[1].Kind != OpenBrightness || g.Tasks[2].Kind != OpenRGB {
		t.Fatalf("tasks: %+v", g.Tasks)
	}
	if r.TryValues(0, nil, "", 100) == nil || r.TryValues(1, map[string]float64{"Brightness": 60}, "", 100) == nil {
		t.Error("measured the wrong thing")
	}
	must(t, r.NextTask(0, ""))
	if r.TryValues(1, map[string]float64{"Brightness": 101}, "", 100) == nil {
		t.Error("took a value that is too high")
	}
	light := follow(t, r, 1, map[string]float64{"Brightness": 60})
	if light.Next["Brightness"] < 75 {
		t.Errorf("a dark monitor ended at %+v: %s", light.Next, light.Why)
	}
	must(t, r.NextTask(1, ""))
	tint := follow(t, r, 2, map[string]float64{"Red": 100, "Green": 100, "Blue": 100})
	first, last := tint.Tries[0], tint.Tries[tint.best()]
	if last.Gray > 0.6*first.Gray { // its channels bend differently, so some is left
		t.Errorf("tint %.1f to %.1f at %+v: %s", first.Gray, last.Gray, last.Values, tint.Why)
	}
	must(t, r.NextTask(2, ""))
	st := r.State()
	if st.Phase != Placing || !st.Guide.Done || len(st.Guide.Kept) != 5 || st.Guide.Kept[1].Was != "60" {
		t.Errorf("%s, kept %+v", st.Phase, st.Guide.Kept)
	}
	must(t, r.BackGuide())
	must(t, r.NextTask(2, ""))
	if s.current == made {
		t.Error("the correction came back too early")
	}
	must(t, r.Measure())
	if st = wait(t, r); st.Phase != Review || st.Guide == nil || s.current != made {
		t.Errorf("%s %q, %s in use", st.Phase, st.Error, s.current)
	}
	must(t, r.Apply(Options{Curve: true, Colors: true}))
	if st = wait(t, r); st.Phase != Done || st.AfterScore.GrayAvg > 1.5 {
		t.Errorf("%s %q %+v", st.Phase, st.Error, st.AfterScore)
	}
}

// Leaving partway puts the correction back, whichever way that happens.
func TestGuidedLeave(t *testing.T) {
	leave := map[string]func(*Runner, *Sim, string){
		"close":    func(r *Runner, _ *Sim, _ string) { must(t, r.Close()) },
		"begin":    func(r *Runner, s *Sim, _ string) { must(t, r.Begin(simKey, "", SimMeter{Sim: s})) },
		"crash":    func(_ *Runner, s *Sim, dir string) { runner(t, s, dir).Recover() },
		"mid-read": func(r *Runner, _ *Sim, _ string) { must(t, r.TryMode("HDR_Game")); must(t, r.Close()) },
		"measuring": func(r *Runner, _ *Sim, _ string) {
			must(t, r.UseMode(""))
			must(t, r.SetOpen(nil))
			must(t, r.Measure())
			wait(t, r)
		},
	}
	for name, f := range leave {
		for _, corrected := range []bool{false, true} {
			s, dir := NewSim(), t.TempDir()
			r, made := guided(t, s, dir, corrected)
			tryMode(t, r, "HDR 1000")
			f(r, s, dir)
			if s.current != made {
				t.Errorf("%s: left with %s", name, s.current)
			}
			want := 1
			if corrected {
				want = 2
			}
			if len(s.profiles) != want {
				t.Errorf("%s: %d profiles", name, len(s.profiles))
			}
		}
	}
}

// A profile the user picks meanwhile is kept, and still doesn't count.
func TestGuidedProfilePickedMeanwhile(t *testing.T) {
	s := NewSim()
	r, _ := guided(t, s, t.TempDir(), true)
	p, err := ParseProfile(s.profiles[SimOriginal])
	must(t, err)
	p.Matrix = mat{{0.9, 0, 0}, {0, 1, 0}, {0, 0, 1}}
	b, err := p.Encode(time.Unix(0, 0))
	must(t, err)
	must(t, s.Install(simKey, "Mine.icm", b))
	tryMode(t, r, "HDR 1000")
	if !s.loaded.Neutral() {
		t.Error("measured with their profile on")
	}
	must(t, r.Close())
	if s.current != "Mine.icm" {
		t.Errorf("left with %s", s.current)
	}
	for n := range s.profiles {
		if strings.Contains(n, "measuring") {
			t.Errorf("%s was left behind", n)
		}
	}
}

func TestGuidedErrors(t *testing.T) {
	s := NewSim()
	r, _ := guided(t, s, "", false)
	panel := s.Panel
	s.Panel = panel.scaleCols(vec{0.01, 0.01, 0.01})
	must(t, r.TryMode("HDR 1000"))
	if st := wait(t, r); st.Phase != Modes || !strings.Contains(st.Error, "almost no light") || len(st.Guide.Modes) != 0 {
		t.Errorf("%s %q", st.Phase, st.Error)
	}
	// A mode that can't be corrected is listed, but never the closest.
	s.Panel = panel.scaleCols(vec{0.3, 0.3, 0.3})
	if g := tryMode(t, r, "Dark").Guide; g.Modes[0].Bad == "" || g.Modes[0].Best {
		t.Errorf("%+v", g.Modes[0])
	}
	s.Panel = panel
	real := r.sys
	r.sys = clickedSystem{s}
	must(t, r.TryMode("HDR 1000"))
	if st := wait(t, r); st.Phase != Modes || !strings.Contains(st.Error, "clicked") || strings.Contains(st.Error, "profile") {
		t.Errorf("%s %q", st.Phase, st.Error)
	}
	r.sys = real
	if NewRunner(s, true, "").StartGuide() == nil {
		t.Error("guided with HDR off")
	}
}

func TestClosestMode(t *testing.T) {
	for _, c := range []struct {
		name     string
		tries    []Try
		best     int
		brighter string
	}{
		{"none", nil, -1, ""},
		{"only a bad one", []Try{{Bad: "x"}}, -1, ""},
		{"closer, with a much brighter one", []Try{{Name: "a", Gray: 9, Peak: 1000}, {Name: "b", Gray: 3, Peak: 500}}, 1, "a"},
		{"as close, but brighter", []Try{{Name: "a", Gray: 3, Peak: 500}, {Name: "b", Gray: 3.5, Peak: 900}}, 1, ""},
		{"unsteady", []Try{{Name: "a", Gray: 3, Swing: -18, Peak: 900}, {Name: "b", Gray: 4, Peak: 900}}, 1, ""},
	} {
		if got := closestMode(c.tries); got != c.best || brighterMode(c.tries, got) != c.brighter {
			t.Errorf("%s: %d %q", c.name, got, brighterMode(c.tries, got))
		}
	}
}

// fake is a monitor whose controls do exactly what the test says.
func fake(task Task, do func(map[string]float64) (light vec, most float64)) (Task, int) {
	values := map[string]float64{}
	for _, c := range task.Controls {
		values[c] = 50
		if task.Kind == OpenRGB {
			values[c] = 100
		}
	}
	task.Top = 100
	for n := 1; ; n++ {
		light, most := do(values)
		var rs []Reading
		for _, p := range task.plan() {
			l := vec{}
			for c := range l {
				l[c] = math.Min(colorsci.PQToNits(float64(p.RGB[c])/maxCode)*light[c], most*light[c]/math.Max(light[0], math.Max(light[1], light[2])))
			}
			rs = append(rs, Reading{Patch: p, XYZ: toXYZ(to2020.apply(l))})
		}
		y, err := newTry(rs)
		if err != nil {
			panic(err)
		}
		y.Values = values
		task.Tries = append(task.Tries, y)
		if task.judge(to2020); task.Settled || n > maxTries {
			return task, n
		}
		values = task.Next
	}
}

func even(k float64) vec { return vec{k, k, k} }

func TestLightAdvice(t *testing.T) {
	task := func(kind, c string) Task { return Task{Kind: kind, Controls: []string{c}} }
	b, c := task(OpenBrightness, "Brightness"), task(OpenContrast, "Contrast")
	for _, x := range []struct {
		name   string
		task   Task
		do     func(v float64) (vec, float64)
		lo, hi float64
	}{
		{"right already", b, func(v float64) (vec, float64) { return even(v / 50), 800 }, 50, 50},
		{"too dark", b, func(v float64) (vec, float64) { return even(v / 80), 10 * v }, 76, 90},
		{"too dark, and no room", b, func(v float64) (vec, float64) { return even(v / 150), 6 * v }, 100, 100},
		{"a bit too bright keeps its light", b, func(v float64) (vec, float64) { return even(v / 40), 16 * v }, 50, 50},
		{"far too bright", b, func(v float64) (vec, float64) { return even(v / 20), 1000 }, 25, 38},
		{"does nothing", b, func(v float64) (vec, float64) { return even(0.8), 800 }, 50, 50},
		{"contrast that cuts highlights", c, func(v float64) (vec, float64) { return even(v / 40), 16 * v }, 50, 50},
		{"contrast that only clips", c, func(v float64) (vec, float64) { return even(v / 40), 800 }, 38, 42},
	} {
		got, n := fake(x.task, func(m map[string]float64) (vec, float64) { return x.do(m[x.task.Controls[0]]) })
		if v := got.Next[x.task.Controls[0]]; !got.Settled || v < x.lo || v > x.hi || n > 6 {
			t.Errorf("%s: %v after %d tries, %s", x.name, v, n, got.Why)
		}
	}
}

func TestTintAdvice(t *testing.T) {
	rgb := Task{Kind: OpenRGB, Controls: []string{"Red", "Green", "Blue"}}
	power := func(p float64) func(float64) float64 { return func(v float64) float64 { return math.Pow(v/100, p) } }
	// As Green was on an AORUS FV43U: almost nothing at first, then a lot.
	uneven := func(v float64) float64 {
		return interpolate([][2]float64{{0, 0.1}, {86, 0.894}, {88, 0.92}, {90, 0.94}, {93, 0.975}, {95, 0.9945}, {100, 1}}, v)
	}
	for _, x := range []struct {
		name string
		do   func(float64) float64
		tint vec
		most int
	}{
		{"light", power(1), vec{0.9, 1, 1.1}, 4},
		{"signal", power(4), vec{0.9, 1, 1.1}, 5},
		{"uneven", uneven, vec{0.92, 1, 0.97}, 7},
		{"no tint", power(1), vec{1, 1, 1}, 1},
	} {
		var greens []float64
		got, n := fake(rgb, func(m map[string]float64) (vec, float64) {
			greens = append(greens, m["Green"])
			return vec{x.tint[0] * x.do(m["Red"]), x.tint[1] * x.do(m["Green"]), x.tint[2] * x.do(m["Blue"])}, 1000
		})
		var l vec
		for c, name := range got.Controls {
			l[c] = x.tint[c] * x.do(got.Next[name])
		}
		spread := math.Max(l[0], math.Max(l[1], l[2])) / math.Min(l[0], math.Min(l[1], l[2]))
		if !got.Settled || spread > 1.045 || n > x.most {
			t.Errorf("%s: %+v after %d tries, %.3f apart, green %v, %s", x.name, got.Next, n, spread, greens, got.Why)
		}
	}
	got, n := fake(rgb, func(map[string]float64) (vec, float64) { return vec{0.9, 1, 1.1}, 1000 })
	if !got.Settled || got.Next["Blue"] != 100 || n > 4 {
		t.Errorf("controls that do nothing: %+v after %d tries, %s", got.Next, n, got.Why)
	}
}

func interpolate(pts [][2]float64, v float64) float64 {
	for i := 1; i < len(pts); i++ {
		if a, b := pts[i-1], pts[i]; v <= b[0] {
			return a[1] + (b[1]-a[1])*(v-a[0])/(b[0]-a[0])
		}
	}
	return pts[len(pts)-1][1]
}
