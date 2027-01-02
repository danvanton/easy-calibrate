package hdr

import (
	"fmt"
	"math"
	"slices"

	"github.com/danvanton/easy-calibrate/internal/colorsci"
)

// Where a monitor runs out of brightness, the plan's steps are too far apart
// to know what it does: an AORUS FV43U goes from 625 to 788 nits between 75 %
// and 80 %, most of it in the first fifth. So the app reads more grays there,
// and then looks for the brightest neutral white by trying mixes of red, green
// and blue (the Top patches) instead of working it out.

const (
	kneeSteps = 5
	topTries  = 8
	// topDone is how even the channels must be to stop looking, and topGood
	// to use the result at all.
	topDone = 0.01
	topGood = 0.03
)

// knee returns the brightest gray of the plan before the monitor runs out, and
// the darkest one that is as bright as it gets.
func knee(rs []Reading) (below, full grayPoint, ok bool) {
	planned := map[float64]bool{}
	for _, p := range Plan() {
		if p.Kind == Gray {
			planned[float64(p.RGB[0])/maxCode] = true
		}
	}
	peak := 0.0
	gs := grays(rs)
	for _, g := range gs {
		if planned[g.v] { // the extra ones can be a little brighter
			peak = math.Max(peak, g.got.Y)
		}
	}
	for _, g := range gs {
		if !planned[g.v] {
			continue
		}
		if g.got.Y >= 0.97*peak {
			return below, g, below.v > 0
		}
		below = g
	}
	return below, full, false
}

// kneePatches are the extra grays.
func kneePatches(rs []Reading) []Patch {
	a, b, ok := knee(rs)
	if !ok {
		return nil
	}
	var out []Patch
	for i := 1; i <= kneeSteps; i++ {
		c := int(math.Round((a.v + (b.v-a.v)*float64(i)/(kneeSteps+1)) * maxCode))
		level := math.Round(1000*float64(c)/maxCode) / 10
		out = append(out, Patch{Kind: Gray, Name: trim(level) + "% gray", Level: level, RGB: [3]int{c, c, c}, Window: patchWindow})
	}
	return out
}

// shares is how much light each channel gives in a reading, relative to what a
// neutral white needs.
func shares(panel mat, got colorsci.XYZ) vec {
	inv := panel.inverse()
	l, need := inv.apply(fromXYZ(got)), inv.apply(to2020.apply(vec{1, 1, 1}))
	for c := range l {
		l[c] /= need[c]
	}
	return l
}

// unevenness is how far apart the channels are.
func unevenness(s vec) float64 {
	return math.Max(s[0], math.Max(s[1], s[2]))/math.Min(s[0], math.Min(s[1], s[2])) - 1
}

// nextTop is the next mix to try, or false when it's found or hopeless.
func nextTop(rs []Reading) (Patch, bool) {
	_, full, ok := knee(rs)
	if !ok {
		return Patch{}, false
	}
	panel, err := panelOf(rs)
	if err != nil {
		return Patch{}, false
	}
	// Every channel's highest useful signal: the darkest gray that is already
	// as bright as it gets, now that there are more of them.
	start := full.v
	for _, g := range grays(rs) {
		if g.got.Y >= 0.97*full.got.Y {
			start = math.Min(start, g.v)
		}
	}
	first := shares(panel, full.got)
	if !(math.Min(first[0], math.Min(first[1], first[2])) > 0) {
		return Patch{}, false
	}
	low := 0
	for c := range first {
		if first[c] < first[low] {
			low = c
		}
	}
	nits := func(code int) float64 { return math.Log(colorsci.PQToNits(float64(code) / maxCode)) }
	type try struct{ x, excess vec }
	at := try{}
	for c := range 3 {
		at.x[c] = math.Log(colorsci.PQToNits(start))
		at.excess[c] = math.Log(first[c] / first[low])
	}
	tries := []try{at}
	for _, r := range rs {
		if r.Patch.Kind != Top {
			continue
		}
		s := shares(panel, r.XYZ)
		if !(math.Min(s[0], math.Min(s[1], s[2])) > 0) || unevenness(s) < topDone {
			return Patch{}, false
		}
		var t try
		for c := range 3 {
			t.x[c], t.excess[c] = nits(r.Patch.RGB[c]), math.Log(s[c]/s[low])
		}
		tries = append(tries, t)
	}
	if len(tries) > topTries {
		return Patch{}, false
	}
	last := tries[len(tries)-1]
	p := Patch{Kind: Top, Name: fmt.Sprintf("Brightest white, try %d", len(tries)), Level: 100, Window: patchWindow}
	p.RGB[low] = int(math.Round(full.v * maxCode))
	for c := range 3 {
		if c == low {
			continue
		}
		slope := 1.0
		if n := len(tries); n > 2 {
			if dx := last.x[c] - tries[n-2].x[c]; math.Abs(dx) > 1e-6 {
				slope = (last.excess[c] - tries[n-2].excess[c]) / dx
			}
		}
		x := last.x[c] - last.excess[c]/math.Min(math.Max(slope, 0.5), 4)
		code := int(math.Round(colorsci.NitsToPQ(math.Exp(x)) * maxCode))
		p.RGB[c] = min(max(code, 1), p.RGB[low])
	}
	for _, r := range rs { // the same again won't help
		if r.Patch.Kind == Top && r.Patch.RGB == p.RGB {
			return Patch{}, false
		}
	}
	return p, true
}

// more is what to read after the plan.
func more(rs []Reading) []Patch {
	if len(rs) == len(Plan()) {
		if ps := kneePatches(rs); len(ps) > 0 {
			return ps
		}
	}
	if !slices.ContainsFunc(rs, func(r Reading) bool { return r.Patch.Kind == Near }) {
		if p, ok := nextTop(rs); ok {
			return []Patch{p}
		}
	}
	if p, ok := nextNear(rs); ok {
		return []Patch{p}
	}
	return nil
}

// mix is the signals of a neutral white.
type mix struct {
	nits   float64
	signal vec
}

// between is a channel's signal for a white between known mixes. Above the
// last one it stays the same.
func between(ms []mix, c int, nits float64) float64 {
	for i := 1; i < len(ms); i++ {
		if a, b := ms[i-1], ms[i]; nits < b.nits {
			from, to := colorsci.NitsToPQ(a.nits), colorsci.NitsToPQ(b.nits)
			return a.signal[c] + (b.signal[c]-a.signal[c])*math.Max(0, (colorsci.NitsToPQ(nits)-from)/(to-from))
		}
	}
	return ms[len(ms)-1].signal[c]
}

// Just below the brightest neutral white, the channels' curves are no help
// either. They were measured with grays, and there the FV43U gives a channel
// more or less light depending on the other two: its 70 % gray came out 11 %
// too dark, and red. So the app tries a few whites there as well.
const (
	nearStep  = 0.015 // between them, as HDR10 signal
	nearSteps = 2
	nearTries = 4    // for each, at most
	nearDone  = 0.02 // how close every channel has to be
	nearGood  = 0.25 // to use it at all, corrected for the rest
)

// nearNits are the whites to look for, darkest first.
func nearNits(top float64) []float64 {
	var out []float64
	for i := nearSteps; i > 0; i-- {
		out = append(out, colorsci.PQToNits(colorsci.NitsToPQ(top)-nearStep*float64(i)))
	}
	return out
}

// tryNear is the readings for one of them: the best mix so far, corrected for
// what was still off, and how far off that one was.
func tryNear(rs []Reading, panel mat, nits float64) (m mix, off float64, n int) {
	type try struct{ x, err vec }
	var tries []try
	for _, r := range rs {
		if r.Patch.Kind != Near || math.Abs(r.Patch.Level-levelOf(nits)) > 0.01 {
			continue
		}
		var t try
		s := shares(panel, r.XYZ)
		for c := range s {
			t.x[c] = math.Log(colorsci.PQToNits(float64(r.Patch.RGB[c]) / maxCode))
			t.err[c] = math.Log(math.Max(s[c], 1e-3) / nits)
		}
		tries = append(tries, t)
	}
	if len(tries) == 0 {
		return mix{}, math.Inf(1), 0
	}
	worst := func(t try) float64 {
		return math.Max(math.Abs(t.err[0]), math.Max(math.Abs(t.err[1]), math.Abs(t.err[2])))
	}
	best := tries[0]
	for _, t := range tries[1:] {
		if worst(t) < worst(best) {
			best = t
		}
	}
	// How much more light a bit more signal gives. All three together can be
	// very steep here, and the difference between them less so.
	mean := func(v vec) float64 { return (v[0] + v[1] + v[2]) / 3 }
	slope := 3.0
	if n := len(tries); n > 1 {
		a, b := tries[n-2], tries[n-1]
		if dx := mean(b.x) - mean(a.x); math.Abs(dx) > 1e-3 {
			slope = math.Min(math.Max((mean(b.err)-mean(a.err))/dx, 1.5), 12)
		}
	}
	m.nits = nits
	// With one try too dark and one too bright, the white is between them, if
	// it's anywhere: the light can jump there, and then a slope leads far off.
	var dark, light *try
	for i := range tries {
		t := &tries[i]
		if e := mean(t.err); e < 0 && (dark == nil || e > mean(dark.err)) {
			dark = t
		} else if e >= 0 && (light == nil || e < mean(light.err)) {
			light = t
		}
	}
	if dark != nil && light != nil && mean(dark.x) < mean(light.x) {
		lo, hi := mean(dark.err), mean(light.err)
		f := -lo / (hi - lo)
		for c := range m.signal {
			x := dark.x[c] + f*(light.x[c]-dark.x[c])
			tint := (1-f)*(dark.err[c]-lo) + f*(light.err[c]-hi)
			m.signal[c] = math.Min(colorsci.NitsToPQ(math.Exp(x-tint/1.5)), 1)
		}
		return m, worst(best), len(tries)
	}
	all := mean(best.err)
	for c := range best.x {
		x := best.x[c] - all/slope - (best.err[c]-all)/1.5
		m.signal[c] = math.Min(colorsci.NitsToPQ(math.Exp(x)), 1)
	}
	return m, worst(best), len(tries)
}

// sends is the signals that the corrected monitor gets for a color, given in
// nits of red, green and blue.
func (c *Correction) sends(rgb vec) (s vec) {
	in := to2020.inverse().apply(c.Matrix.apply(to2020.apply(rgb)))
	for i := range s {
		at := math.Min(math.Max(colorsci.NitsToPQ(math.Max(in[i], 0)), 0), 1) * (curveSize - 1)
		k := min(int(at), curveSize-2)
		f := at - float64(k)
		s[i] = c.Curves[i][k]*(1-f) + c.Curves[i][k+1]*f
	}
	return s
}

// levelOf names a white in a patch, in percent of the signal.
func levelOf(nits float64) float64 { return math.Round(1e4*colorsci.NitsToPQ(nits)) / 100 }

// nextNear is the next of those whites to try, or false when they are done.
func nextNear(rs []Reading) (Patch, bool) {
	panel, err := panelOf(rs)
	if err != nil {
		return Patch{}, false
	}
	_, top, ok := brightestWhite(rs, panel)
	if !ok {
		return Patch{}, false
	}
	for _, nits := range nearNits(top) {
		m, off, n := tryNear(rs, panel, nits)
		if n >= nearTries || off < nearDone {
			continue
		}
		if n == 0 { // what the correction would use as it is
			c, err := Solve(rs, Options{Curve: true, Colors: true})
			if err != nil {
				return Patch{}, false
			}
			m.signal = c.sends(vec{nits, nits, nits})
		}
		p := Patch{Kind: Near, Name: fmt.Sprintf("White at %.0f nits, try %d", nits, n+1), Level: levelOf(nits), Window: patchWindow}
		for c, v := range m.signal {
			p.RGB[c] = int(math.Round(v * maxCode))
		}
		if slices.ContainsFunc(rs, func(r Reading) bool { return r.Patch.Kind == Near && r.Patch.RGB == p.RGB }) {
			continue // the same again won't help
		}
		return p, true
	}
	return Patch{}, false
}

// nearWhites are the mixes that were found, darkest first.
func nearWhites(rs []Reading, panel mat) []mix {
	_, top, ok := brightestWhite(rs, panel)
	if !ok {
		return nil
	}
	var out []mix
	for _, nits := range nearNits(top) {
		if m, off, _ := tryNear(rs, panel, nits); off < nearGood {
			out = append(out, m)
		}
	}
	return out
}

// brightestWhite is the best mix that was found, if it is good enough.
func brightestWhite(rs []Reading, panel mat) (signal vec, nits float64, ok bool) {
	best := topGood
	for _, r := range rs {
		if r.Patch.Kind != Top {
			continue
		}
		s := shares(panel, r.XYZ)
		if !(math.Min(s[0], math.Min(s[1], s[2])) > 0) {
			continue
		}
		if u := unevenness(s); u < best {
			best, nits, ok = u, r.XYZ.Y, true
			for c := range signal {
				signal[c] = float64(r.Patch.RGB[c]) / maxCode
			}
		}
	}
	return signal, nits, ok
}
