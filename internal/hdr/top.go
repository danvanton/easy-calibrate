package hdr

import (
	"fmt"
	"math"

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
	if p, ok := nextTop(rs); ok {
		return []Patch{p}
	}
	return nil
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
