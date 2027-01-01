package hdr

import (
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/danvanton/easy-calibrate/internal/colorsci"
)

// The same calibration with HDR off: the monitor's own controls stay as they
// are, and a Windows color profile does the correcting. Signals are plain sRGB
// then, and everything is relative to the brightest white.

// Target curves for SDR, in Options.Gamma.
const (
	Gamma22   = "2.2"
	Gamma24   = "2.4"
	GammaSRGB = "srgb"
)

// decode is how much light a target curve asks for at a signal, from 0 to 1.
func decode(gamma string, v float64) float64 {
	switch gamma {
	case Gamma24:
		return math.Pow(v, 2.4)
	case GammaSRGB:
		if v <= 0.04045 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	return math.Pow(v, 2.2)
}

// fromSRGB turns linear sRGB into XYZ.
var fromSRGB = func() (m mat) {
	for c := range 3 {
		var rgb [3]float64
		rgb[c] = 1
		v := fromXYZ(colorsci.RGBToXYZ(rgb, colorsci.Rec709))
		for r := range 3 {
			m[r][c] = v[r]
		}
	}
	return m
}()

var srgbPrimaries = [4][2]float64{{0.64, 0.33}, {0.30, 0.60}, {0.15, 0.06}, {colorsci.D65x, colorsci.D65y}}

func sdrColor(name string, rgb [3]float64, level float64) Patch {
	p := Patch{Kind: Color, Name: name, Color: name, Level: level, Window: patchWindow}
	for c, v := range rgb {
		p.RGB[c] = int(math.Round(v * maxCode))
	}
	return p
}

func sdrFullColors() []Patch {
	var out []Patch
	for _, c := range colorParts {
		out = append(out, sdrColor(c.name, c.rgb, 100))
	}
	return out
}

// sdrMixed are colors between gray and full, which are only there to check.
func sdrMixed() []Patch {
	out := []Patch{}
	for _, c := range colorParts[:3] {
		half := c.rgb
		for i := range half {
			half[i] = 0.25 + 0.5*half[i]
		}
		out = append(out, sdrColor("Soft "+lower(c.name), half, 75))
	}
	return append(out, sdrColor("Skin", [3]float64{0.76, 0.59, 0.51}, 76))
}

func sdrPlan() []Patch {
	out := []Patch{again(gray(refLevel))}
	for l := 0.0; l <= 100; l += 5 {
		out = append(out, gray(l))
	}
	out = append(out, again(gray(refLevel)))
	out = append(out, sdrFullColors()...)
	out = append(out, sdrMixed()...)
	return append(out, again(gray(refLevel)))
}

func sdrCheckPlan() []Patch {
	var out []Patch
	for _, l := range []float64{0, 5, 10, 20, 30, 40, 50, 60, 70, 80, 90, 100} {
		out = append(out, gray(l))
	}
	return append(append(out, sdrFullColors()...), sdrMixed()...)
}

func sdrCheck(rs []Reading) error {
	gs := grays(rs)
	if len(gs) < 5 || gs[len(gs)-1].v != 1 {
		return errors.New("too few readings")
	}
	white := gs[len(gs)-1].got.Y
	for i, g := range gs {
		if !(g.got.X >= 0 && g.got.Y >= 0 && g.got.Z >= 0) || math.IsInf(g.got.X+g.got.Y+g.got.Z, 0) {
			return errors.New("the meter gave a reading that isn't a color")
		}
		if i > 0 && g.v >= 0.2 && g.got.Y <= gs[i-1].got.Y {
			return fmt.Errorf("a brighter gray measured darker (%.1f nits, then %.1f). Did the meter slip off the square? If not, turn off dynamic contrast and local dimming in the monitor's menu", gs[i-1].got.Y, g.got.Y)
		}
		if k := g.got.Y / white; g.v > 0.45 && g.v < 0.55 && !(k > 0.07 && k < 0.5) {
			return fmt.Errorf("middle gray measured %.0f %% as bright as white, which can't be right. Check that the meter is flat on the square, and that dynamic contrast and local dimming are off in the monitor's menu", 100*k)
		}
	}
	if white < 20 {
		return fmt.Errorf("white measured only %.1f nits. Is the meter on the square?", white)
	}
	return nil
}

// sdrResponse is one channel's light, relative to gamma 2.2, which keeps the
// ratios close to even. From 0 to the channel's own maximum (about 1).
type sdrResponse []point

func (r sdrResponse) table() []float64 {
	const n = 8192
	out := make([]float64, n+1)
	for i := 1; i <= n; i++ {
		v := float64(i) / n
		j := slices.IndexFunc(r, func(p point) bool { return p.v >= v })
		ratio := r[len(r)-1].ratio
		if j == 0 {
			ratio = r[0].ratio
		} else if j > 0 {
			a, b := r[j-1], r[j]
			f := (v - a.v) / (b.v - a.v)
			ratio = math.Exp(math.Log(a.ratio)*(1-f) + math.Log(b.ratio)*f)
		}
		out[i] = math.Max(ratio*math.Pow(v, 2.2), out[i-1])
	}
	return out
}

// sdrPanel fits the light of full red, green and blue, in nits, to the full
// colors and white.
func sdrPanel(rs []Reading, white, black colorsci.XYZ) (mat, error) {
	var ata, atb mat
	n := 0
	add := func(in vec, got colorsci.XYZ) {
		w := 1 / math.Max(got.Y, 1)
		out := vec{got.X - black.X, got.Y - black.Y, got.Z - black.Z}
		for i := range 3 {
			for j := range 3 {
				ata[i][j] += w * w * in[i] * in[j]
				atb[i][j] += w * w * out[i] * in[j]
			}
		}
		n++
	}
	for _, r := range rs {
		if r.Patch.Kind == Color && r.Patch.Level == 100 {
			add(vec{float64(r.Patch.RGB[0]) / maxCode, float64(r.Patch.RGB[1]) / maxCode, float64(r.Patch.RGB[2]) / maxCode}, r.XYZ)
		}
	}
	if n < 6 || !(ata.det() > 0) {
		return mat{}, errors.New("the color readings are missing")
	}
	add(vec{1, 1, 1}, white)
	m := atb.mul(ata.inverse())
	if k := m.det() / (fromSRGB.det() * math.Pow(white.Y, 3)); !(k > 0.2 && k < 5) {
		return mat{}, errors.New("the color readings are too far off to correct. Did the meter slip off the square?")
	}
	// White must come out exactly.
	s := m.inverse().apply(vec{white.X - black.X, white.Y - black.Y, white.Z - black.Z})
	for c := range s {
		if !(s[c] > 0) {
			return mat{}, errors.New("white is too far from white to correct")
		}
	}
	return m.scaleCols(s), nil
}

// sdrSolve works out the correction. Windows turns the signal into light as
// sRGB does, applies the matrix, turns it back and then applies the curves. The
// matrix leaves grays as they are, so it only mixes colors; the curves set the
// white balance and the brightness of every gray. That way grays come out
// right even if a graphics card uses gamma 2.2 instead of sRGB in between.
func sdrSolve(rs []Reading, opt Options) (*Correction, error) {
	if err := sdrCheck(rs); err != nil {
		return nil, err
	}
	trim, err := trimOf(opt)
	if err != nil {
		return nil, err
	}
	gs := grays(rs)
	white := gs[len(gs)-1].got
	black, _ := meanOf(rs, Gray, 0)
	panel, err := sdrPanel(rs, white, black)
	if err != nil {
		return nil, err
	}
	inv := panel.inverse()

	// What each channel gives at each gray, as a part of its own maximum.
	split := func(g grayPoint) vec {
		return inv.apply(vec{g.got.X - black.X, g.got.Y - black.Y, g.got.Z - black.Z})
	}
	first := slices.IndexFunc(gs, func(g grayPoint) bool { return g.got.Y-black.Y >= colorFloor })
	sure := split(gs[first])
	var tables [3][]float64
	for c := range 3 {
		var r sdrResponse
		for i, g := range gs {
			l := 0.0
			if i < first { // too dark for the meter's color
				l = sure[c] * math.Max(g.got.Y-black.Y, 1e-4) / (gs[first].got.Y - black.Y)
			} else {
				l = split(g)[c]
			}
			if !(l > 0) {
				return nil, fmt.Errorf("the %.0f %% gray is too far from gray to correct", 100*g.v)
			}
			r = append(r, point{g.v, l / math.Pow(g.v, 2.2)})
		}
		tables[c] = r.table()
	}

	need := inv.apply(fromSRGB.apply(trim)) // per nit of white
	limit := math.Inf(1)
	for c := range need {
		if !(need[c] > 0) {
			return nil, errors.New("the color readings are too far off to correct")
		}
		limit = math.Min(limit, 1/need[c])
	}
	light := func(v float64) float64 { return decode(opt.Gamma, v) }
	if !opt.Curve { // as bright as it was, relative to white
		light = func(v float64) float64 {
			i := slices.IndexFunc(gs, func(g grayPoint) bool { return g.v >= v })
			rel := func(g grayPoint) float64 {
				return math.Max(g.got.Y-black.Y, 1e-4) / (white.Y - black.Y) / math.Pow(g.v, 2.2)
			}
			k := rel(gs[max(i, 0)])
			if i > 0 {
				f := (v - gs[i-1].v) / (gs[i].v - gs[i-1].v)
				k = math.Exp(math.Log(rel(gs[i-1]))*(1-f) + math.Log(k)*f)
			}
			return k * math.Pow(v, 2.2)
		}
	}
	out := &Correction{Matrix: identity, Min: black.Y, Gamma: opt.Gamma}
	for c := range 3 {
		out.Curves[c] = make([]float64, curveSize)
		for i := 1; i < curveSize; i++ {
			v := signal(tables[c], need[c]*limit*light(float64(i)/(curveSize-1)))
			out.Curves[c][i] = math.Min(math.Max(v, out.Curves[c][i-1]), 1)
		}
	}
	// What programs that manage color themselves are told about the result.
	d65 := [2]float64{colorsci.D65x, colorsci.D65y}
	out.Primaries[3] = d65
	shown := panel
	if opt.Colors {
		neutral := inv.apply(fromSRGB.apply(vec{1, 1, 1}))
		mix := inv.mul(fromSRGB)
		for r := range 3 {
			for c := range 3 {
				mix[r][c] /= neutral[r]
			}
		}
		out.Matrix = fromSRGB.mul(mix).mul(fromSRGB.inverse())
		shown = fromSRGB
	}
	for c := range 3 {
		sum := shown[0][c] + shown[1][c] + shown[2][c]
		x, y := shown[0][c]/sum, shown[1][c]/sum
		if k := 0.999 / (x + y); k < 1 { // a strong red, give or take the meter
			x, y = x*k, y*k
		}
		out.Primaries[c] = [2]float64{x, y}
	}
	out.Peak = limit*fromSRGB.apply(trim)[1] + black.Y
	out.Full = out.Peak
	return out, nil
}

func sdrEvaluate(rs []Reading, opt Options) (Score, []Result) {
	var s Score
	var out []Result
	w, _ := meanOf(rs, Gray, 100)
	black, _ := meanOf(rs, Gray, 0)
	s.Peak, s.Black = w.Y, black.Y
	light := func(v float64) float64 { return (w.Y - black.Y) * decode(opt.Gamma, v) }
	nGray, nColor := 0, 0
	for _, p := range sdrCheckPlan() {
		if p.Kind == Gray {
			got, n := meanOf(rs, Gray, p.Level)
			if n == 0 || p.Level == 0 {
				continue
			}
			r := Result{Name: p.Name, Level: p.Level, Want: black.Y + light(p.Level/100), Got: got.Y, DE: colorsci.GrayDeltaE2000Ref(got, s.Peak)}
			b := colorsci.RGBBalance(got, colorsci.Rec709)
			r.Balance = &[3]float64{b.R, b.G, b.B}
			r.LightErr = 100 * (r.Got/r.Want - 1)
			r.Unsure = r.Want < colorFloor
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
			var l vec
			for c := range l {
				l[c] = light(float64(p.RGB[c]) / maxCode)
			}
			want := fromSRGB.apply(l)
			for c, k := range fromXYZ(colorsci.D65(black.Y)) {
				want[c] += k
			}
			white := colorsci.D65(w.Y)
			de := colorsci.DeltaE2000(colorsci.ToLab(toXYZ(want), white), colorsci.ToLab(r.XYZ, white))
			out = append(out, Result{Name: p.Name, Level: p.Level, Color: p.Color, Want: want[1], Got: r.XYZ.Y, LightErr: 100 * (r.XYZ.Y/want[1] - 1), DE: de})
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

func sdrDoubts(rs []Reading) []string {
	out := drift(rs)
	white, _ := meanOf(rs, Gray, 100)
	black, _ := meanOf(rs, Gray, 0)
	sum, n := 0.0, 0
	for _, r := range rs {
		if r.Patch.Kind == Color && r.Patch.Level == 100 && slices.Contains([]string{"Red", "Green", "Blue"}, r.Patch.Name) {
			sum += r.XYZ.Y - black.Y
			n++
		}
	}
	if n == 3 && white.Y > black.Y {
		if k := 100 * (sum/(white.Y-black.Y) - 1); math.Abs(k) > 6 {
			out = append(out, fmt.Sprintf("Red, green and blue add up to %+.0f %% of white, so the monitor changes the picture by itself. Turn off dynamic contrast, local dimming and color enhancements in its menu, and measure again.", k))
		}
	}
	return out
}

// science is what differs between calibrating in HDR and with HDR off.
type science struct {
	plan, checkPlan func() []Patch
	more            func([]Reading) []Patch // what to read after the plan, if anything
	check           func([]Reading) error
	solve           func([]Reading, Options) (*Correction, error)
	evaluate        func([]Reading, Options) (Score, []Result)
	doubts          func([]Reading) []string
}

func scienceOf(sdr bool) science {
	if sdr {
		return science{sdrPlan, sdrCheckPlan, nil, sdrCheck, sdrSolve, sdrEvaluate, sdrDoubts}
	}
	return science{Plan, CheckPlan, more, Check, Solve, func(rs []Reading, _ Options) (Score, []Result) { return Evaluate(rs) }, Doubts}
}
