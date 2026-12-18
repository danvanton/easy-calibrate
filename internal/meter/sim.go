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
	Noise                float64 // relative noise, e.g. 0.002
	rng                  *rand.Rand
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
		Noise: 0.002,
		rng:   rand.New(rand.NewSource(1)),
	}
}

// Show sets the pattern on screen.
func (t *SimTV) Show(signal float64) { t.mu.Lock(); t.Signal = signal; t.mu.Unlock() }

// Adjust applies a logged menu change, such as ("Blue Gain", -2). Unknown
// controls are ignored, as a real TV's other menus wouldn't change the sim.
func (t *SimTV) Adjust(control string, delta float64) {
	t.mu.Lock()
	defer t.mu.Unlock()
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
	if strings.Contains(c, "gain") {
		t.Gain[ch] += delta
	} else if strings.Contains(c, "offset") {
		t.Offset[ch] += delta
	}
}

func (t *SimTV) luminance(v float64) float64 {
	if t.HDR {
		return math.Min(colorsci.PQToNits(v), t.Peak)
	}
	return colorsci.BT1886(v, t.Peak, t.Black)
}

// XYZ is what a perfect meter would read right now.
func (t *SimTV) XYZ() colorsci.XYZ {
	t.mu.Lock()
	defer t.mu.Unlock()
	v := t.Signal
	Y := t.luminance(v)
	// Gain errors weigh in toward white, offset errors toward black.
	wGain := math.Min(1, v)
	wOff := math.Max(0, 1-v/0.4)
	var rgb [3]float64
	for i := 0; i < 3; i++ {
		g := 1 + (t.GainErr[i]+t.Gain[i]*t.GainStep)/100*wGain
		o := 1 + (t.OffsetErr[i]+t.Offset[i]*t.OffsetStep)/100*wOff
		rgb[i] = Y * g * o
	}
	// Linear Rec.709 RGB to XYZ (D65).
	x := 0.4123908*rgb[0] + 0.3575843*rgb[1] + 0.1804808*rgb[2]
	y := 0.2126390*rgb[0] + 0.7151687*rgb[1] + 0.0721923*rgb[2]
	z := 0.0193308*rgb[0] + 0.1191948*rgb[1] + 0.9505322*rgb[2]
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
