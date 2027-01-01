package hdr

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/danvanton/easy-calibrate/internal/colorsci"
)

// Getting the monitor close with its own HDR settings, before the correction:
// what is read after each change, and what to change next. guided.go has the
// steps around it.

// Try is the monitor measured at one choice or at one set of values.
type Try struct {
	Name   string             `json:"name,omitempty"`   // of a mode or another choice
	Values map[string]float64 `json:"values,omitempty"` // by control. Never changed once made.

	Gray  float64 `json:"gray"`            // tint of the grays, delta E 2000
	Color float64 `json:"color,omitempty"` // error of the colors, delta E 2000
	Light float64 `json:"light"`           // how far the grays' brightness is off, percent
	Peak  float64 `json:"peak"`            // brightest white, nits
	// Swing is how much the same gray changed after something brighter, percent.
	Swing float64 `json:"swing,omitempty"`
	// Balance is the red, green and blue of the middle grays, in percent.
	Balance *[3]float64 `json:"balance,omitempty"`
	// Bad says why the correction couldn't work with this.
	Bad      string    `json:"bad,omitempty"`
	Best     bool      `json:"best,omitempty"`
	Readings []Reading `json:"readings,omitempty"`
}

// The plans are short, because someone is waiting to make the next change. As
// in Plan, everything follows something darker.

// modePlan is for comparing whole modes.
func modePlan() []Patch {
	out := []Patch{again(gray(10))}
	for _, l := range []float64{20, 30, 40, 50, 60, 70, 75, 100} {
		out = append(out, gray(l))
	}
	out = append(out, again(gray(refLevel)), again(gray(leadLevel)))
	for _, c := range colorParts[:3] {
		out = append(out, colorPatch(Color, c.name, c.rgb, colorsci.Rec709, colorNits))
	}
	return out
}

// lightPlan is for Brightness and Contrast.
func lightPlan() []Patch {
	return []Patch{again(gray(leadLevel)), gray(40), gray(50), gray(60), gray(75), gray(100)}
}

// tintPlan is for red, green and blue, and for the color temperature: grays
// well away from where the monitor runs out of one color.
func tintPlan() []Patch {
	return []Patch{again(gray(leadLevel)), gray(50), gray(65)}
}

// newTry scores readings. An error means that they aren't worth keeping.
func newTry(rs []Reading) (Try, error) {
	gs := grays(rs)
	for i, g := range gs {
		if !(g.got.X >= 0 && g.got.Y >= 0 && g.got.Z >= 0) || math.IsInf(g.got.X+g.got.Y+g.got.Z, 0) {
			return Try{}, errors.New("the meter gave a reading that isn't a color")
		}
		if i > 0 && g.want < 200 && g.got.Y <= gs[i-1].got.Y {
			return Try{}, fmt.Errorf("a brighter gray measured darker (%.1f nits, then %.1f). Did the meter slip off the square?", gs[i-1].got.Y, g.got.Y)
		}
	}
	s, _ := Evaluate(rs)
	if !(s.Peak > 20) {
		return Try{}, errors.New("the meter saw almost no light. Is it flat on the square?")
	}
	t := Try{Gray: s.GrayAvg, Color: s.ColorAvg, Light: s.LightAvg, Peak: s.Peak, Readings: rs}
	if len(gs) >= 5 {
		if err := Check(rs); err != nil {
			t.Bad = "Too dark or too bright for the app to correct."
		}
	}
	if first, _ := meanOf(rs, Gray, refLevel); first.Y > 0 {
		if _, then := repeats(rs); then > 0 {
			t.Swing = 100 * (then/first.Y - 1)
		}
		b := colorsci.RGBBalance(first, colorsci.Rec709)
		t.Balance = &[3]float64{b.R, b.G, b.B}
	}
	return t, nil
}

// off is one number for how far from HDR10 a mode is. Light counts as in
// Score.Total, and so does light that depends on what was shown before, which
// no correction can fix.
func (t Try) off() float64 { return t.Gray + t.Color + t.Light/5 + math.Abs(t.Swing)/5 }

// closestMode marks the mode to use and returns its place, or -1. Between two
// that are about as close, the brighter one is better.
func closestMode(tries []Try) int {
	best := -1
	for i, t := range tries {
		tries[i].Best = false
		if t.Bad != "" {
			continue
		}
		if best < 0 {
			best = i
			continue
		}
		b := tries[best]
		if d := t.off() - b.off(); d < -1 || (d <= 1 && t.Peak > b.Peak*1.05) || (d < 0 && t.Peak > b.Peak*0.95) {
			best = i
		}
	}
	if best >= 0 {
		tries[best].Best = true
	}
	return best
}

// brighterMode is the name of a mode that is a lot brighter than the closest
// one, for people who would rather have that.
func brighterMode(tries []Try, best int) string {
	name, peak := "", 0.0
	for i, t := range tries {
		if best >= 0 && i != best && t.Bad == "" && t.Peak > 1.25*tries[best].Peak && t.Peak > peak {
			name, peak = t.Name, t.Peak
		}
	}
	return name
}

// ---------- One control ----------

// at is a control's value and what it did: the natural logarithm of light
// relative to what HDR10 asks for.
type at struct{ v, light float64 }

// minResponse is the least a control must do over a tenth of its range to be
// worth turning.
const minResponse = 0.01

// evenEnough is how close two channels should get.
// 2 % between red and green on a wide gamut panel is a delta E 2000 of over 2.
const evenEnough = 0.008

// dead says whether a control hardly does anything.
func dead(pts []at, top float64) bool {
	lo, hi := pts[0], pts[0]
	dark, bright := pts[0].light, pts[0].light
	for _, p := range pts {
		if p.v < lo.v {
			lo = p
		}
		if p.v > hi.v {
			hi = p
		}
		dark, bright = math.Min(dark, p.light), math.Max(bright, p.light)
	}
	return hi.v-lo.v >= top/10 && bright-dark < minResponse
}

// propose is the value to try next for a control to give the light wanted.
// Controls can respond unevenly (Green on an AORUS FV43U took 0.5 % off in its
// first five steps and 10 % in the next nine), so it goes by the newest change,
// goes at most twice as far as the last time, and no further than last time if
// that did much less than expected. It stays between a value known to be too
// low and one known to be too high.
func propose(pts []at, want, top float64) float64 {
	now := pts[len(pts)-1]
	slope := 2 / math.Max(now.v, top/5) // somewhere between light and signal
	limit := top / 5
	for i := len(pts) - 2; i >= 0; i-- {
		dv := now.v - pts[i].v
		if dv == 0 {
			continue
		}
		s := (now.light - pts[i].light) / dv
		if s < slope/3 {
			limit = math.Abs(dv)
		} else {
			limit = 2 * math.Abs(dv)
		}
		if s > slope/20 {
			slope = s
		}
		break
	}
	move := math.Max(-limit, math.Min((want-now.light)/slope, limit))
	to := math.Round(now.v + move)
	if to == now.v && math.Abs(want-now.light) > evenEnough {
		to += math.Copysign(1, want-now.light)
	}
	low, high := math.Inf(-1), math.Inf(1)
	for _, p := range pts {
		if p.light < want {
			low = math.Max(low, p.v)
		} else {
			high = math.Min(high, p.v)
		}
	}
	if low < high && (to <= low || to >= high) && !math.IsInf(high-low, 0) {
		to = math.Round((low + high) / 2)
	}
	return math.Max(0, math.Min(to, top))
}

// ---------- The tasks ----------

// What someone can say is open in the monitor's menu.
const (
	OpenExtras     = "extras"     // Dark Enhance and the like
	OpenDimming    = "dimming"    // local dimming
	OpenTemp       = "temp"       // a list of color temperatures
	OpenBrightness = "brightness" //
	OpenContrast   = "contrast"   //
	OpenRGB        = "rgb"        // red, green and blue
)

// taskOrder is the order to go through them in: first what changes everything
// after it, and red, green and blue last, because their values count most.
var taskOrder = []string{OpenExtras, OpenDimming, OpenTemp, OpenBrightness, OpenContrast, OpenRGB}

// Task is one setting to get right, or red, green and blue together.
type Task struct {
	Kind     string   `json:"kind"`               // one of the Open constants
	Controls []string `json:"controls,omitempty"` // with a value each
	Top      float64  `json:"top,omitempty"`      // their highest value
	Tries    []Try    `json:"tries,omitempty"`
	// Next is what to set now. Once it is settled, that is what to keep.
	Next    map[string]float64 `json:"next,omitempty"`
	Choice  string             `json:"choice,omitempty"` // the same for the color temperature
	Settled bool               `json:"settled,omitempty"`
	Why     string             `json:"why,omitempty"`
}

func newTasks(open []string) []Task {
	var out []Task
	for _, k := range taskOrder {
		if !slices.Contains(open, k) {
			continue
		}
		t := Task{Kind: k}
		switch k {
		case OpenTemp:
			if slices.Contains(open, OpenRGB) {
				continue // the one that leaves red, green and blue open is the only choice
			}
		case OpenBrightness:
			t.Controls = []string{"Brightness"}
		case OpenContrast:
			t.Controls = []string{"Contrast"}
		case OpenRGB:
			t.Controls = []string{"Red", "Green", "Blue"}
		}
		out = append(out, t)
	}
	return out
}

func (t Task) plan() []Patch {
	if t.Kind == OpenBrightness || t.Kind == OpenContrast {
		return lightPlan()
	}
	return tintPlan()
}

// maxTries is when to stop asking for changes to one setting.
const maxTries = 8

// judge looks at the tries so far and says what to do next. panel is what the
// monitor's red, green and blue look like.
func (t *Task) judge(panel mat) {
	t.Next, t.Choice, t.Settled, t.Why = nil, "", false, ""
	if len(t.Tries) == 0 {
		return
	}
	best := t.best()
	for i := range t.Tries {
		t.Tries[i].Best = i == best
	}
	switch t.Kind {
	case OpenTemp:
		t.Choice = t.Tries[best].Name
	case OpenRGB:
		t.judgeTint(panel, best)
	default:
		t.judgeLight(best)
	}
}

// best is the place of the best try. For Brightness and Contrast, lost light
// counts for more than light in the wrong place: the correction can move light,
// but it can't make any.
func (t *Task) best() int {
	peak := 0.0
	for _, y := range t.Tries {
		peak = math.Max(peak, y.Peak)
	}
	cost := func(y Try) float64 {
		if t.Kind == OpenBrightness || t.Kind == OpenContrast {
			return y.Gray + y.Light/5 + 100*(1-y.Peak/peak)/3
		}
		return y.Gray
	}
	best := 0
	for i, y := range t.Tries {
		if cost(y) < cost(t.Tries[best]) {
			best = i
		}
	}
	return best
}

func (t *Task) settle(i int, why string) {
	t.Settled, t.Next, t.Why = true, t.Tries[i].Values, why
}

// stuck says whether trying more isn't worth it.
func (t *Task) stuck(best int) bool {
	return len(t.Tries) >= maxTries || best <= len(t.Tries)-4
}

// tried says whether these values were measured already.
func (t *Task) tried(values map[string]float64) bool {
	return slices.ContainsFunc(t.Tries, func(y Try) bool {
		for c, v := range values {
			if y.Values[c] != v {
				return false
			}
		}
		return true
	})
}

func (t *Task) judgeLight(best int) {
	control := t.Controls[0]
	var pts []at
	for _, y := range t.Tries {
		pts = append(pts, at{y.Values[control], lightOf(y.Readings)})
	}
	now := pts[len(pts)-1]
	last := len(t.Tries) - 1
	percent := 100 * (math.Exp(now.light) - 1)
	want := 0.0
	switch {
	case dead(pts, t.Top):
		t.settle(0, control+" hardly changes anything in this mode, so leave it as it was.")
		return
	case last > 0 && best != last && now.v < pts[best].v && t.Tries[last].Peak < 0.97*t.Tries[best].Peak:
		t.settle(best, fmt.Sprintf("%s %g takes too much off the brightest white. The correction can take the grays down without that.", control, now.v))
		return
	case now.light < math.Log(0.95):
		if now.v >= t.Top {
			t.settle(best, fmt.Sprintf("The grays are still %.0f %% too dark, but %s is as high as it goes. The correction does the rest.", -percent, control))
			return
		}
		t.Why = fmt.Sprintf("The grays are %.0f %% darker than HDR10 asks.", -percent)
	case t.Kind == OpenBrightness && now.light > math.Log(2):
		want = math.Log(1.5)
		t.Why = "The grays are more than twice as bright as HDR10 asks, which is too far to correct well."
	case t.Kind == OpenBrightness && now.light > math.Log(1.05):
		t.settle(best, fmt.Sprintf("The grays are %.0f %% brighter than HDR10 asks. That's fine: the correction takes them down, and highlights keep their light.", percent))
		return
	case t.Kind == OpenContrast && now.light > math.Log(1.05):
		t.Why = fmt.Sprintf("The grays are %.0f %% brighter than HDR10 asks. A lower Contrast can fix that, as long as the brightest white stays.", percent)
	default:
		t.settle(best, "The grays are about as bright as HDR10 asks.")
		return
	}
	next := map[string]float64{control: propose(pts, want, t.Top)}
	if t.stuck(best) || t.tried(next) {
		t.settle(best, "More changes wouldn't help much. The correction does the rest.")
		return
	}
	t.Next = next
}

// lightOf is how bright the middle grays are.
func lightOf(rs []Reading) float64 {
	sum, n := 0.0, 0.0
	for _, g := range grays(rs) {
		if g.want > 20 && g.want < 300 {
			sum, n = sum+math.Log(g.got.Y/g.want), n+1
		}
	}
	return sum / n
}

func (t *Task) judgeTint(panel mat, best int) {
	var pts [3][]at
	ok := true
	for _, y := range t.Tries {
		l, fine := channelsOf(y.Readings, panel)
		ok = ok && fine
		for c, name := range t.Controls {
			pts[c] = append(pts[c], at{y.Values[name], l[c]})
		}
	}
	if !ok {
		t.settle(best, "The grays are too far from gray to work out the next change. The correction does the rest.")
		return
	}
	last := len(t.Tries) - 1
	// A color that can't go up any more is what the others come down to.
	// Otherwise they meet in the middle.
	want := math.Inf(1)
	var all []float64
	var idle []string
	moves := false
	for c := range pts {
		now := pts[c][last]
		all = append(all, now.light)
		if dead(pts[c], t.Top) {
			idle = append(idle, t.Controls[c])
		} else if now.v < t.Top {
			continue
		}
		want = math.Min(want, now.light)
	}
	if math.IsInf(want, 1) {
		slices.Sort(all)
		want = all[1]
	}
	next := map[string]float64{}
	for c, name := range t.Controls {
		next[name] = pts[c][last].v
		if slices.Contains(idle, name) {
			next[name] = pts[c][0].v
			continue
		} else if math.Abs(want-pts[c][last].light) <= evenEnough {
			continue
		}
		next[name] = propose(pts[c], want, t.Top)
		moves = moves || next[name] != pts[c][last].v
	}
	switch {
	case !moves && len(idle) > 0:
		t.Settled, t.Next = true, next
		t.Why = fmt.Sprintf("%s hardly changes anything in this mode, so leave it as it was. The correction does the rest.", strings.Join(idle, " and "))
	case !moves:
		t.settle(best, "Red, green and blue are about even now.")
	case t.stuck(best) || t.tried(next):
		t.settle(best, "More changes wouldn't help much. The correction does the rest.")
	default:
		t.Next, t.Why = next, "Gray should have the same red, green and blue. "+tintWords(t.Tries[last])
	}
}

// tintWords names the color there is too much of.
func tintWords(y Try) string {
	b := y.Balance
	if b == nil {
		return ""
	}
	most := 0
	for c := range b {
		if b[c] > b[most] {
			most = c
		}
	}
	return fmt.Sprintf("Now there is too much %s.", []string{"red", "green", "blue"}[most])
}

// channelsOf is how much light each of the monitor's colors gives in the
// middle grays, where the three are the same for a gray without a tint.
func channelsOf(rs []Reading, panel mat) (out vec, ok bool) {
	inv := panel.inverse()
	need := inv.apply(fromXYZ(colorsci.D65(1)))
	gs := grays(rs)
	for _, g := range gs {
		l := inv.apply(fromXYZ(g.got))
		for c := range l {
			if !(l[c] > 0 && need[c] > 0) {
				return out, false
			}
			out[c] += math.Log(l[c]/need[c]/g.want) / float64(len(gs))
		}
	}
	return out, len(gs) > 0
}
