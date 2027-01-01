package meter

import (
	"context"
	"fmt"
	"math"
	"math/rand"
	"strings"
	"sync"
	"time"

	"github.com/danvanton/easy-calibrate/internal/colorsci"
)

// SimTV is a pretend TV for trying the app, and for tests. It has RGB Gain and
// Offset errors that respond to the same menu changes the user logs, so the
// guided loop can be walked end to end without a meter.
type SimTV struct {
	mu sync.Mutex
	// Signal is the normalized non-linear signal (0..1) of the pattern on screen.
	Signal float64
	// HDR selects PQ; otherwise BT.1886 with Peak as white.
	HDR   bool
	Peak  float64 // nits
	Black float64 // nits
	// Gain and Offset are the TV's current menu values per channel (R, G, B).
	Gain, Offset [3]float64
	// GainErr and OffsetErr are the panel's built-in errors, in percent of
	// channel output at full and near-black.
	GainErr, OffsetErr [3]float64
	// GainStep and OffsetStep are percent change per menu click.
	GainStep, OffsetStep float64
	// ColorErr is each color's built-in error, and ColorStep what one click of
	// its Hue, Saturation and Brightness controls does. Hue turns the other
	// way for some colors, and Saturation also shifts lightness a little, as
	// on real TVs.
	ColorErr  map[string]colorsci.LCh
	ColorStep map[string][3]colorsci.LCh
	// MaxChroma caps a color's CIELAB chroma: the edge of the panel's gamut.
	MaxChroma map[string]float64
	// Bright and Contrast are menu values. Bright is right at BrightOK; each
	// click above it lifts the dark grays by BrightStep (natural log, at 10 %).
	// Above ContrastOK each click clips another 2 % of the signal range.
	Bright, BrightOK, BrightStep float64
	Contrast, ContrastOK         float64
	// Gammas is what each choice in the TV's Gamma menu does, and Gamma the
	// one picked. A choice that isn't listed is right.
	Gammas map[string]float64
	Gamma  string
	// Presets is how much each Color Temperature choice adds to GainErr, and
	// Preset the one picked. A choice that isn't listed adds nothing.
	Presets map[string][3]float64
	Preset  string
	// Ceil is the most light each channel can give, in nits; 0 for no limit.
	Ceil [3]float64
	// OffsetLift is how much of an Offset change also shows on bright grays.
	OffsetLift float64
	// BlindBlue is the light level in nits below which the meter misses most blue.
	BlindBlue float64
	color     string // color on screen, "" for gray
	rel       colorsci.XYZ
	colorCtl  map[string][3]float64
	point     map[int][3]float64 // multi-point clicks by the level in the control's name
	// PointScale is where the multi-point controls really work, as a share of
	// the level in their name. 0 means right where it says.
	PointScale float64
	Noise      float64 // relative noise, e.g. 0.002
	rng        *rand.Rand
}

// NewSimTV returns a TV that is a little too blue in the highlights and a
// little green near black, like many TVs out of the box.
func NewSimTV(hdr bool) *SimTV {
	peak := 120.0
	if hdr {
		peak = 1000
	}
	return &SimTV{
		HDR: hdr, Peak: peak, Black: 0.02,
		GainErr:   [3]float64{-6, 2, 9},
		OffsetErr: [3]float64{-4, 7, 3},
		GainStep:  0.8, OffsetStep: 1.6,
		Noise:  0.002,
		Bright: 50, BrightOK: 47, BrightStep: 0.45,
		Contrast: 50, ContrastOK: 50,
		ColorErr: map[string]colorsci.LCh{
			"Red":     {L: 2, C: 7, H: 5},
			"Green":   {L: -3, C: -8, H: -5},
			"Blue":    {L: 2, C: 4, H: -5},
			"Cyan":    {L: -1, C: -6, H: 6},
			"Magenta": {L: 3, C: 6, H: -4},
			"Yellow":  {L: 1, C: -7, H: 4},
		},
		ColorStep: map[string][3]colorsci.LCh{
			"Red":     simColorStep(0.7),
			"Green":   simColorStep(-0.6),
			"Blue":    simColorStep(0.5),
			"Cyan":    simColorStep(-0.8),
			"Magenta": simColorStep(0.6),
			"Yellow":  simColorStep(-0.5),
		},
		colorCtl: map[string][3]float64{},
		point:    map[int][3]float64{},
		rng:      rand.New(rand.NewSource(1)),
	}
}

// NewSimMonitor returns a computer monitor that is too blue, as many are out
// of the box, and whose Gamma choices measure 0.2 or so above their names.
func NewSimMonitor() *SimTV {
	t := NewSimTV(false)
	t.Peak, t.Black = 180, 0.05
	t.Bright, t.BrightOK = 13, 13 // only noted: it is the light level, which the app leaves alone
	t.GainErr, t.OffsetErr = [3]float64{-5, 1, 8}, [3]float64{-1, 1.5, 1}
	t.Gammas = map[string]float64{"": 2.45, "1.8": 1.95, "2.0": 2.2, "2.2": 2.45, "2.4": 2.65, "2.6": 2.85}
	for c, e := range t.ColorErr {
		e.L /= 3 // the color tuner can't change lightness
		t.ColorErr[c] = e
	}
	return t
}

func simColorStep(hue float64) [3]colorsci.LCh {
	return [3]colorsci.LCh{{H: hue}, {C: 0.9, L: -0.15}, {L: 0.5}}
}

// Show puts a gray pattern on screen.
func (t *SimTV) Show(signal float64) { t.ShowColor(signal, "", colorsci.XYZ{}) }

// ShowColor puts a color pattern on screen: its signal level, name, and the
// XYZ it stands for relative to white at that level.
func (t *SimTV) ShowColor(signal float64, color string, rel colorsci.XYZ) {
	t.mu.Lock()
	t.Signal, t.color, t.rel = signal, color, rel
	t.mu.Unlock()
}

// Adjust applies a logged menu change, such as ("Blue Gain", -2). Unknown
// controls are ignored, as a real TV's other menus wouldn't change the sim.
func (t *SimTV) Adjust(control string, delta float64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if color, kind, ok := strings.Cut(control, " "); ok {
		if _, known := t.ColorStep[color]; known {
			for i, k := range []string{"Hue", "Saturation", "Brightness"} {
				if kind == k {
					v := t.colorCtl[color]
					v[i] += delta
					t.colorCtl[color] = v
					return
				}
			}
		}
	}
	switch control {
	case "Brightness":
		t.Bright += delta
	case "Contrast":
		t.Contrast += delta
	}
	c := strings.ToLower(control)
	ch := -1
	switch {
	case strings.HasPrefix(c, "red"):
		ch = 0
	case strings.HasPrefix(c, "green"):
		ch = 1
	case strings.HasPrefix(c, "blue"):
		ch = 2
	}
	if ch < 0 {
		return
	}
	if !strings.Contains(c, " ") { // a monitor's only control for this color
		t.Gain[ch] += delta
		return
	}
	var level int
	if _, err := fmt.Sscanf(c[strings.Index(c, " ")+1:], "%d%%", &level); err == nil && strings.HasSuffix(c, "%") {
		v := t.point[level]
		v[ch] += delta
		t.point[level] = v
	} else if strings.Contains(c, "gain") {
		t.Gain[ch] += delta
	} else if strings.Contains(c, "offset") {
		t.Offset[ch] += delta
	}
}

// Choose applies a logged change of a setting that is picked by name.
func (t *SimTV) Choose(setting, choice string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	switch setting {
	case "Gamma":
		t.Gamma = choice
	case "Color temperature":
		t.Preset = choice
	}
}

// Demo is what the demo TV's menus offer in the guided setup. Like some real
// TVs, its BT.1886 isn't what the name says.
var Demo = struct {
	Gammas  map[string]float64
	Presets map[string][3]float64
	Choices map[string][]string
}{
	Gammas:  map[string]float64{"1.8": 1.8, "2.0": 2, "2.2": 2.05, "2.4": 2.4, "BT.1886": 2.2},
	Presets: map[string][3]float64{"Cool": {-9, 0, 16}, "Standard": {-4, 0, 6}, "Warm1": {4, 0, -7}, "Warm2": {11, 0, -18}},
	Choices: map[string][]string{
		"Gamma":             {"1.8", "2.0", "2.2", "2.4", "BT.1886"},
		"Color temperature": {"Cool", "Standard", "Warm1", "Warm2"},
	},
}

func (t *SimTV) luminance(v float64) float64 {
	if t.HDR {
		return math.Min(colorsci.PQToNits(v), t.Peak)
	}
	if g, ok := t.Gammas[t.Gamma]; ok {
		return colorsci.PowerGamma(v, g, t.Peak, t.Black)
	}
	return colorsci.BT1886(v, t.Peak, t.Black)
}

// XYZ is what a perfect meter would read right now.
func (t *SimTV) XYZ() colorsci.XYZ {
	t.mu.Lock()
	defer t.mu.Unlock()
	v := math.Max(0, math.Min(t.Signal, 1-math.Max(0, t.Contrast-t.ContrastOK)*0.02))
	Y := t.luminance(v)
	// Gain errors weigh in toward white, offset errors toward black.
	wGain := math.Min(1, v)
	wOff := math.Max(t.OffsetLift, 1-v/0.4)
	if t.color == "" && v > 0 {
		Y *= math.Exp((t.Bright - t.BrightOK) * t.BrightStep * math.Min(1, math.Pow(0.1/v, 1.7)))
	}
	if !(Y > 0) {
		return colorsci.XYZ{}
	}
	var rgb [3]float64
	for i := 0; i < 3; i++ {
		g := 1 + (t.GainErr[i]+t.Presets[t.Preset][i]+t.Gain[i]*t.GainStep)/100*wGain
		o := 1 + (t.OffsetErr[i]+t.Offset[i]*t.OffsetStep)/100*wOff
		rgb[i] = Y * g * o
		// Each multi-point control works around its own level and fades out
		// 10 % away, so neighbors overlap.
		for level, clicks := range t.point {
			at := float64(level)
			if t.PointScale > 0 {
				at *= t.PointScale
			}
			w := math.Max(0, 1-math.Abs(v*100-at)/10)
			rgb[i] *= 1 + clicks[i]*0.7/100*w
		}
		if t.Ceil[i] > 0 {
			rgb[i] = math.Min(rgb[i], t.Ceil[i])
		}
		if i == 2 && Y < t.BlindBlue {
			rgb[i] *= 0.1
		}
	}
	// Linear Rec.709 RGB to XYZ (D65).
	x := 0.4123908*rgb[0] + 0.3575843*rgb[1] + 0.1804808*rgb[2]
	y := 0.2126390*rgb[0] + 0.7151687*rgb[1] + 0.0721923*rgb[2]
	z := 0.0193308*rgb[0] + 0.1191948*rgb[1] + 0.9505322*rgb[2]
	if step, ok := t.ColorStep[t.color]; ok {
		white := colorsci.D65(Y)
		c := colorsci.ToLab(t.rel.Scale(Y), white).LCh()
		e := t.ColorErr[t.color]
		c.L, c.C, c.H = c.L+e.L, c.C+e.C, c.H+e.H
		for i, clicks := range t.colorCtl[t.color] {
			c.L += clicks * step[i].L
			c.C += clicks * step[i].C
			c.H += clicks * step[i].H
		}
		c.C = math.Max(c.C, 0)
		if m := t.MaxChroma[t.color]; m > 0 {
			c.C = math.Min(c.C, m)
		}
		out := colorsci.FromLab(c.Lab(), white)
		// The white balance tint carries over to the colors.
		x, y, z = out.X*x/white.X, out.Y*y/white.Y, math.Max(out.Z, 0)*z/white.Z
	}
	n := 1 + t.Noise*t.rng.NormFloat64()
	nc := func() float64 { return 1 + t.Noise*0.5*t.rng.NormFloat64() }
	return colorsci.XYZ{X: x * n * nc(), Y: y * n, Z: z * n * nc()}
}

// SimMeter reads a SimTV.
type SimMeter struct {
	TV    *SimTV
	Delay time.Duration
}

// Read implements Meter.
func (m *SimMeter) Read(ctx context.Context) (Reading, error) {
	select {
	case <-time.After(m.Delay):
	case <-ctx.Done():
		return Reading{}, ctx.Err()
	}
	c := m.TV.XYZ()
	x, y := c.Chromaticity()
	raw := fmt.Sprintf("Result is XYZ: %.6f %.6f %.6f, Yxy: %.6f %.6f %.6f (simulated)", c.X, c.Y, c.Z, c.Y, x, y)
	return Reading{XYZ: c, Raw: raw, Time: time.Now()}, nil
}

// Describe implements Meter.
func (m *SimMeter) Describe() string { return "Simulated meter and TV (demo mode)" }

// Close implements Meter.
func (m *SimMeter) Close() error { return nil }
