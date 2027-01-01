package hdr

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/danvanton/easy-calibrate/internal/colorsci"
)

// Reading is one measured patch.
type Reading struct {
	Patch Patch        `json:"patch"`
	XYZ   colorsci.XYZ `json:"xyz"`
	Raw   string       `json:"raw,omitempty"`
	Time  time.Time    `json:"time,omitzero"`
}

// Options is what the correction should change. Grays are always made neutral.
type Options struct {
	Curve  bool `json:"curve"`  // also make each gray as bright as HDR10 asks
	Colors bool `json:"colors"` // also correct the colors
	// Trim is a change to white by eye, in percent of red, green and blue, for
	// when white measures right but still looks tinted.
	Trim [3]float64 `json:"trim"`
	// Gamma is the curve to aim for with HDR off: 2.2, 2.4 or srgb.
	Gamma string `json:"gamma,omitempty"`
}

// MaxTrim is the largest change to white by eye, in percent.
const MaxTrim = 15

// Correction is what goes into the profile.
type Correction struct {
	Matrix mat
	Curves [3][]float64
	Peak   float64 // the brightest white afterwards, in nits
	Full   float64 // the brightest full white screen afterwards
	// Limited: no neutral white was found near the monitor's peak, so the
	// brightest white is clearly darker than it could be.
	Limited bool

	// Only with HDR off: the black level, and what the result looks like to
	// programs that manage color themselves.
	Min       float64
	Primaries [4][2]float64
	Gamma     string
}

const (
	// colorFloor is the light in nits below which a colorimeter's color isn't
	// trusted. The Spyder5 loses blue at about 0.3 nits. Darker grays get the
	// color correction of the darkest trusted one.
	colorFloor = 2.0
	// curveSize is the number of entries per curve. Windows allows 4096;
	// 1024 is one per step of a 10-bit signal.
	curveSize = 1024
	// maxRatio is how far from the HDR10 curve a monitor may be between
	// 2 and 200 nits. Beyond it, something else is wrong.
	maxRatio = 2.5
	// dimBelow is where a monitor may be darker than that: local dimming can
	// turn a small dark patch on black down a lot.
	dimBelow = 10.0
)

// point is how much light a channel gives at a signal, relative to what PQ
// asks for.
type point struct{ v, ratio float64 }

// response is one channel of the monitor.
type response []point

// light is the channel's output for a signal, in nits of white. Ratios are
// interpolated as logarithms, which follows the flat top of a monitor that
// has run out of brightness.
func (r response) light(v float64) float64 {
	pq := colorsci.PQToNits(v)
	i := slices.IndexFunc(r, func(p point) bool { return p.v >= v })
	switch {
	case i == 0:
		return r[0].ratio * pq
	case i < 0:
		return r[len(r)-1].ratio * pq
	}
	a, b := r[i-1], r[i]
	f := (v - a.v) / (b.v - a.v)
	return pq * math.Exp(math.Log(a.ratio)*(1-f)+math.Log(b.ratio)*f)
}

// table samples a response so that it can be looked up backwards.
func (r response) table() []float64 {
	const n = 8192
	out := make([]float64, n+1)
	for i := range out {
		out[i] = r.light(float64(i) / n)
		if i > 0 {
			out[i] = math.Max(out[i], out[i-1])
		}
	}
	return out
}

// signal is the lowest signal that gives this much light.
func signal(table []float64, light float64) float64 {
	n := len(table) - 1
	i, _ := slices.BinarySearch(table, light)
	if i == 0 {
		return 0
	}
	if i > n {
		i, _ = slices.BinarySearch(table, table[n])
		return float64(i) / float64(n)
	}
	a, b := table[i-1], table[i]
	return (float64(i-1) + (light-a)/(b-a)) / float64(n)
}

func meanOf(rs []Reading, kind string, level float64) (colorsci.XYZ, int) {
	var sum colorsci.XYZ
	n := 0
	for _, r := range rs {
		if r.Patch.Kind == kind && r.Patch.Level == level && !r.Patch.Repeat {
			sum.X, sum.Y, sum.Z = sum.X+r.XYZ.X, sum.Y+r.XYZ.Y, sum.Z+r.XYZ.Z
			n++
		}
	}
	if n == 0 {
		return sum, 0
	}
	return sum.Scale(1 / float64(n)), n
}

type grayPoint struct {
	v    float64 // signal
	want float64 // nits
	got  colorsci.XYZ
}

// grays are the gray steps above black, darkest first, without the repeats.
func grays(rs []Reading) []grayPoint {
	var out []grayPoint
	for _, r := range rs {
		v := float64(r.Patch.RGB[0]) / maxCode
		if r.Patch.Kind != Gray || r.Patch.Repeat || v == 0 || slices.ContainsFunc(out, func(g grayPoint) bool { return g.v == v }) {
			continue
		}
		got, _ := meanOf(rs, Gray, r.Patch.Level)
		out = append(out, grayPoint{v, colorsci.PQToNits(v), got})
	}
	slices.SortFunc(out, func(a, b grayPoint) int { return int(math.Copysign(1, a.v-b.v)) })
	return out
}

// Check refuses readings that can't be a monitor following HDR10, before
// anything is worked out from them.
func Check(rs []Reading) error {
	gs := grays(rs)
	if len(gs) < 5 {
		return errors.New("too few readings")
	}
	for i, g := range gs {
		if !(g.got.X >= 0 && g.got.Y >= 0 && g.got.Z >= 0) || math.IsInf(g.got.X+g.got.Y+g.got.Z, 0) {
			return errors.New("the meter gave a reading that isn't a color")
		}
		if i > 0 && g.want >= colorFloor && g.want < 200 && g.got.Y <= gs[i-1].got.Y {
			return fmt.Errorf("a brighter gray measured darker (%.1f nits, then %.1f). Did the meter slip off the square?", gs[i-1].got.Y, g.got.Y)
		}
		if g.want >= colorFloor && g.want < 200 {
			if k := g.got.Y / g.want; (k < 1/maxRatio && g.want >= dimBelow) || k > maxRatio {
				return fmt.Errorf("a gray that should be %.0f nits measured %.1f. Check that the meter is flat on the square. If the monitor's menu lets you change Dark Enhance and Light Enhance (or similar settings), set them to 0 or off", g.want, g.got.Y)
			}
		}
	}
	return nil
}

// trimOf is the change to white by eye as a factor for each channel. It only
// ever takes light away, so white stays within reach.
func trimOf(opt Options) (trim vec, err error) {
	top := math.Max(opt.Trim[0], math.Max(opt.Trim[1], opt.Trim[2]))
	for c, t := range opt.Trim {
		if !(math.Abs(t) <= MaxTrim) {
			return trim, fmt.Errorf("the change to white can be at most %d %%", MaxTrim)
		}
		trim[c] = (100 + t) / (100 + top)
	}
	return trim, nil
}

// Solve works out the correction. The monitor is taken to be three channels
// that each have their own curve and add up:
//
//	measured = black + panel * light(signal)
//
// where signal is the BT.2020 PQ signal on the cable, which is also what the
// profile's curves work on. The panel matrix and the curves depend on each
// other, so they are worked out in turns.
func Solve(rs []Reading, opt Options) (*Correction, error) {
	if err := Check(rs); err != nil {
		return nil, err
	}
	trim, err := trimOf(opt)
	if err != nil {
		return nil, err
	}
	gs := grays(rs)
	panel, curves, err := model(rs, opt.Colors)
	if err != nil {
		return nil, err
	}
	toWhite := to2020.scaleCols(trim).mul(to2020.inverse())
	// The matrix leaves the brightness of white alone. That part goes into the
	// curves, so that no graphics card has to handle a matrix far from 1.
	m := to2020.mul(panel.inverse()).mul(toWhite)
	gain := m.apply(fromXYZ(colorsci.D65(1)))[1]
	out := &Correction{Matrix: m.mul(mat{{1 / gain, 0, 0}, {0, 1 / gain, 0}, {0, 0, 1 / gain}})}

	// The brightest white that all three channels can reach together with
	// signals whose effect is known. Above it the curves go to the brightest
	// neutral white that was found, if any, and then stay flat, or the
	// brightest whites would take a tint.
	need := panel.inverse().apply(to2020.apply(trim))
	var tables [3][]float64
	known := math.Inf(1)
	last := gs[len(gs)-1].v
	if below, _, ok := knee(rs); ok {
		last = below.v
	}
	for c := range 3 {
		tables[c] = curves[c].table()
		known = math.Min(known, curves[c].light(last)/need[c])
	}
	limit := known
	byCurve := func(nits float64) (s vec) {
		for c := range s {
			s[c] = signal(tables[c], need[c]*nits)
		}
		return s
	}
	trimmed := func(s vec) vec {
		for c := range s {
			s[c] = colorsci.NitsToPQ(colorsci.PQToNits(s[c]) * trim[c])
		}
		return s
	}
	// The mixes that are known to give a white, darkest first.
	var mixes []mix
	if s, nits, ok := brightestWhite(rs, panel); ok && nits > known {
		s = trimmed(s)
		at := byCurve(known)
		if s[0] >= at[0] && s[1] >= at[1] && s[2] >= at[2] {
			limit = nits
			for _, m := range nearWhites(rs, panel) {
				if m.nits < nits {
					mixes = append(mixes, mix{m.nits, trimmed(m.signal)})
				}
			}
			mixes = append(mixes, mix{nits, s})
			// The curves can't go down again, so a darker white that asks for
			// more of a channel would tint everything above it.
			for i := len(mixes) - 2; i >= 0; i-- {
				for c := range s {
					mixes[i].signal[c] = math.Min(mixes[i].signal[c], mixes[i+1].signal[c])
				}
			}
		}
	}
	// Up to here the curves are good enough.
	plain := known
	if len(mixes) > 1 {
		plain = math.Min(plain, colorsci.PQToNits(colorsci.NitsToPQ(mixes[0].nits)-nearStep))
	}
	// send is the signal for a channel that gives a white of this many nits.
	send := func(c int, nits float64) float64 {
		if nits <= plain {
			return signal(tables[c], need[c]*nits)
		}
		return between(append([]mix{{plain, byCurve(plain)}}, mixes...), c, nits)
	}
	// How bright a gray should be when limit nits of it can be reached.
	bright := func(nits float64) float64 { return nits }
	if !opt.Curve { // as bright as it was
		var was response
		for _, g := range gs {
			was = append(was, point{g.v, g.got.Y / g.want})
		}
		table := was.table()
		bright = func(nits float64) float64 {
			return table[int(math.Round(math.Min(colorsci.NitsToPQ(nits), 1)*float64(len(table)-1)))]
		}
	}
	for c := range 3 {
		out.Curves[c] = make([]float64, curveSize)
		for i := range out.Curves[c] {
			nits := colorsci.PQToNits(float64(i)/(curveSize-1)) * gain / need[c]
			v := send(c, bright(nits))
			if i > 0 {
				v = math.Max(v, out.Curves[c][i-1])
			}
			out.Curves[c][i] = math.Min(v, 1)
		}
	}
	peak := 0.0
	for _, g := range gs {
		peak = math.Max(peak, g.got.Y)
	}
	out.Peak = math.Min(peak, limit*to2020.apply(trim)[1])
	out.Limited = limit == known && known < 0.9*peak
	out.Full = out.Peak
	if f, n := meanOf(rs, Full, 100); n > 0 {
		out.Full = math.Min(out.Peak, f.Y*out.Peak/peak)
	}
	return out, nil
}

// model works out the panel matrix and the channels' curves. Without colors,
// the panel is taken to be exactly BT.2020.
func model(rs []Reading, colors bool) (panel mat, curves [3]response, err error) {
	gs := grays(rs)
	ref := gs[slices.IndexFunc(gs, func(g grayPoint) bool { return g.want == colorNits })]
	black, _ := meanOf(rs, Gray, 0)

	curves = [3]response{{{refLevel / 100.0, 1}}, {{refLevel / 100.0, 1}}, {{refLevel / 100.0, 1}}}
	for range 8 {
		panel = to2020
		if colors {
			if panel, err = fitPanel(rs, gs, curves, black); err != nil {
				return panel, curves, err
			}
		}
		// The reference gray must come out exactly.
		s := panel.inverse().apply(fromXYZ(ref.got))
		for c := range s {
			if !(s[c] > 0) {
				return panel, curves, errors.New("the gray readings are too far from gray to correct")
			}
			s[c] /= ref.want
		}
		panel = panel.scaleCols(s)
		if curves, err = channelCurves(gs, panel); err != nil {
			return panel, curves, err
		}
		if !colors {
			break
		}
	}
	return panel, curves, nil
}

func panelOf(rs []Reading) (mat, error) {
	panel, _, err := model(rs, true)
	return panel, err
}

// fitPanel finds the color of each channel, by least squares over the color
// patches and the grays near their brightness.
func fitPanel(rs []Reading, gs []grayPoint, curves [3]response, black colorsci.XYZ) (mat, error) {
	var ata mat
	var atb mat // by XYZ component
	add := func(in vec, got colorsci.XYZ) {
		w := 1 / math.Max(got.Y, 1)
		out := vec{got.X - black.X, got.Y - black.Y, got.Z - black.Z}
		for i := range 3 {
			for j := range 3 {
				ata[i][j] += w * w * in[i] * in[j]
				atb[i][j] += w * w * out[i] * in[j]
			}
		}
	}
	n := 0
	for _, r := range rs {
		if r.Patch.Kind != Color || len(r.Patch.Name) > 6 && r.Patch.Name[:6] == "Strong" {
			continue
		}
		var in vec
		for c := range in {
			in[c] = curves[c].light(float64(r.Patch.RGB[c]) / maxCode)
		}
		add(in, r.XYZ)
		n++
	}
	if n < 3 {
		return mat{}, errors.New("the color readings are missing")
	}
	for _, g := range gs {
		if g.want > 40 && g.want < 200 {
			add(vec{curves[0].light(g.v), curves[1].light(g.v), curves[2].light(g.v)}, g.got)
		}
	}
	if !(ata.det() > 0) {
		return mat{}, errors.New("the color readings can't be told apart. Did the meter slip off the square?")
	}
	m := atb.mul(ata.inverse())
	// A panel turned inside out, or with hardly any color, means the wrong
	// patches were read. How bright it is doesn't matter here: Check looks at
	// that, and a screen with dark grays can still have the right colors.
	white := m[1][0] + m[1][1] + m[1][2]
	if k := m.det() / to2020.det() / (white * white * white); !(white > 0 && k > 0.2 && k < 5) {
		return mat{}, errors.New("the color readings are too far off to correct. Did the meter slip off the square?")
	}
	return m, nil
}

// channelCurves splits the grays into the three channels' output.
func channelCurves(gs []grayPoint, panel mat) ([3]response, error) {
	var out [3]response
	inv := panel.inverse()
	first := slices.IndexFunc(gs, func(g grayPoint) bool { return g.want >= colorFloor && g.got.Y >= colorFloor/2 })
	if first < 0 {
		return out, errors.New("the grays are too dark to measure")
	}
	split := func(g grayPoint) (vec, error) {
		l := inv.apply(fromXYZ(g.got))
		for c := range l {
			if l[c] /= g.want; !(l[c] > 0) {
				return l, fmt.Errorf("the %.0f-nit gray is too far from gray to correct", g.want)
			}
		}
		return l, nil
	}
	darkest, err := split(gs[first])
	if err != nil {
		return out, err
	}
	for i, g := range gs {
		l := darkest
		if i < first {
			k := (g.got.Y / g.want) / (gs[first].got.Y / gs[first].want)
			k = math.Min(math.Max(k, 0.5), 2)
			for c := range l {
				l[c] *= k
			}
		} else if l, err = split(g); err != nil {
			return out, err
		}
		for c := range l {
			out[c] = append(out[c], point{g.v, l[c]})
		}
	}
	return out, nil
}

// Score sums up how right a set of readings is.
type Score struct {
	GrayAvg  float64 `json:"grayAvg"`  // tint of the grays, delta E 2000
	GrayMax  float64 `json:"grayMax"`  //
	ColorAvg float64 `json:"colorAvg"` // whole error of the colors, delta E 2000
	ColorMax float64 `json:"colorMax"` //
	LightAvg float64 `json:"lightAvg"` // how far the grays' brightness is off, percent
	Peak     float64 `json:"peak"`     // brightest white, nits
	Black    float64 `json:"black"`    // nits
}

// Total is one number to tell better from worse with.
func (s Score) Total() float64 { return s.GrayAvg + s.ColorAvg + s.LightAvg/5 }

// Result is one scored patch, for the report.
type Result struct {
	Name     string      `json:"name"`
	Level    float64     `json:"level"`
	Color    string      `json:"color,omitempty"`
	Want     float64     `json:"want"` // nits
	Got      float64     `json:"got"`
	LightErr float64     `json:"lightErr"` // percent
	DE       float64     `json:"de"`
	Balance  *[3]float64 `json:"balance,omitempty"` // red, green, blue in percent, for grays
	// Unsure: too dark for the meter's color to be trusted, so it isn't scored.
	Unsure bool `json:"unsure,omitempty"`
}

// Evaluate scores the patches that CheckPlan reads, so that the scores before
// and after compare. Grays brighter than the monitor can show aren't scored.
func Evaluate(rs []Reading) (Score, []Result) {
	var s Score
	var out []Result
	gs := grays(rs)
	for _, g := range gs {
		s.Peak = math.Max(s.Peak, g.got.Y)
	}
	black, _ := meanOf(rs, Gray, 0)
	s.Black = black.Y
	nGray, nColor := 0, 0
	for _, p := range CheckPlan() {
		want := p.Target()
		if p.Kind == Gray {
			got, n := meanOf(rs, Gray, p.Level)
			if n == 0 || p.Level == 0 || p.Repeat {
				continue
			}
			r := Result{Name: p.Name, Level: p.Level, Want: math.Min(want.Y, s.Peak), Got: got.Y, DE: colorsci.GrayDeltaE2000Ref(got, s.Peak)}
			b := colorsci.RGBBalance(got, colorsci.Rec709)
			r.Balance = &[3]float64{b.R, b.G, b.B}
			r.LightErr = 100 * (r.Got/r.Want - 1)
			r.Unsure = want.Y < colorFloor
			if !r.Unsure {
				s.GrayAvg, s.GrayMax, s.LightAvg = s.GrayAvg+r.DE, math.Max(s.GrayMax, r.DE), s.LightAvg+math.Abs(r.LightErr)
				nGray++
			}
			out = append(out, r)
			continue
		}
		for _, r := range rs {
			if r.Patch.Kind != Color || r.Patch.Name != p.Name {
				continue
			}
			white := colorsci.D65(colorNits)
			de := colorsci.DeltaE2000(colorsci.ToLab(want, white), colorsci.ToLab(r.XYZ, white))
			out = append(out, Result{Name: p.Name, Level: p.Level, Color: p.Color, Want: want.Y, Got: r.XYZ.Y, LightErr: 100 * (r.XYZ.Y/want.Y - 1), DE: de})
			s.ColorAvg, s.ColorMax = s.ColorAvg+de, math.Max(s.ColorMax, de)
			nColor++
			break
		}
	}
	if nGray > 0 {
		s.GrayAvg, s.LightAvg = s.GrayAvg/float64(nGray), s.LightAvg/float64(nGray)
	}
	if nColor > 0 {
		s.ColorAvg /= float64(nColor)
	}
	return s, out
}

// repeats is the range that the reference gray measured when it came back.
func repeats(rs []Reading) (lo, hi float64) {
	lo = math.Inf(1)
	for _, r := range rs {
		if r.Patch.Kind == Gray && r.Patch.Level == refLevel && r.Patch.Repeat {
			lo, hi = math.Min(lo, r.XYZ.Y), math.Max(hi, r.XYZ.Y)
		}
	}
	return lo, hi
}

// drift is a note if those differ.
func drift(rs []Reading) []string {
	var out []string
	lo, hi := repeats(rs)
	if hi > lo*1.03 {
		out = append(out, fmt.Sprintf("The same gray measured between %.1f and %.1f nits during the run. Let the monitor warm up for 30 minutes, and check that the meter didn't move.", lo, hi))
	}
	return out
}

// Doubts are reasons to trust the readings less. Nothing waits for them.
func Doubts(rs []Reading) []string {
	out := drift(rs)
	if lo, hi := repeats(rs); hi > 0 {
		if g, n := meanOf(rs, Gray, refLevel); n > 0 {
			if k := 100 * ((lo+hi)/2/g.Y - 1); math.Abs(k) > 6 {
				out = append(out, fmt.Sprintf("The same gray measured %.0f nits after something darker and %.0f nits after something brighter. Local dimming can do that. The tint can still be corrected, but how bright grays are will keep varying with the picture.", g.Y, (lo+hi)/2))
			}
		}
	}
	if slices.ContainsFunc(grays(rs), func(g grayPoint) bool {
		return g.want >= colorFloor && g.want < dimBelow && g.got.Y < 0.6*g.want
	}) {
		out = append(out, "The dark grays measured much darker than they should. Local dimming can do that to a small square on a black screen. If shadows look too bright in games after correcting, correct again with “Correct how bright each gray is” turned off.")
	}
	sum := 0.0
	n := 0
	for _, r := range rs {
		if r.Patch.Kind == Sum {
			sum += r.XYZ.Y
			n++
		}
	}
	if white, m := meanOf(rs, Gray, sumLevel); n == 3 && m > 0 && white.Y > 0 {
		if k := 100 * (sum/white.Y - 1); math.Abs(k) > 6 {
			out = append(out, fmt.Sprintf("Bright red, green and blue add up to %+.0f %% of white. Either the monitor mixes bright colors differently, or the meter isn't even at this brightness, so the brightest parts are less certain.", k))
		}
	}
	return out
}
