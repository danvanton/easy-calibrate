package hdr

import (
	"context"
	"fmt"
	"maps"
	"math"
	"math/rand"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/danvanton/easy-calibrate/internal/colorsci"
	"github.com/danvanton/easy-calibrate/internal/meter"
)

// Sim is a pretend Windows PC with an HDR monitor, for the demo and for tests.
// It applies the installed profile's own bytes the way Microsoft documents it,
// so a mistake in the profile shows up in the readings.
type Sim struct {
	mu       sync.Mutex
	profiles map[string][]byte
	current  string
	loaded   *Profile // what the graphics card applies
	shown    Patch
	rng      *rand.Rand
	sdr      bool

	// Plain22: the graphics card works with gamma 2.2 instead of sRGB.
	Plain22 bool

	// Panel turns the monitor's linear red, green and blue into XYZ.
	Panel mat
	// Gamma bends each channel's light: 1 follows HDR10 exactly.
	Gamma [3]float64
	Max   vec // the most light per channel, in nits of white
	Black float64
	Noise float64
	// Dimming turns the light down for a patch around this many nits or
	// darker, as local dimming does for a small patch on black. 0 for none.
	Dimming float64
	// Lasting is how much darker (0.18 for 18 %) middle grays come out after
	// something brighter than after something darker, as on an AORUS FV43U.
	Lasting float64
	// Jump is the signal from which a channel is at its full light, after
	// giving only 60 % of what HDR10 asks below it. 0 for none. With Boost,
	// it is the light behind all channels that jumps.
	Jump   float64
	Boost  bool
	bright bool // the last clearly dark or bright patch was bright

	// Transposed applies the matrix the wrong way round, and Stubborn ignores
	// new profiles, for tests.
	Transposed, Stubborn bool
	// NeedsReload: a new profile only counts once HDR was switched off and on.
	NeedsReload bool
	// Dim makes it a laptop's own screen: Windows takes this share of the light
	// (0.64) and says that the screen can do that much more. 0 for a monitor.
	Dim float64
	// Spreads: how soon it runs out of brightness depends on the peak in the
	// profile, as on a Zenbook.
	Spreads bool
	// set is what the pretend monitor's own menu is set to: see Adjust.
	set map[string]string
	// OnShow is called for each patch shown.
	OnShow func(Patch)
}

const simKey = "demo"

// SimOriginal is the profile that the demo PC starts with.
const SimOriginal = "HDR Calibrated Profile (demo).icm"

// NewSim returns a monitor that is too blue, a little too dark in the middle,
// and whose red is a bit orange.
func NewSim() *Sim {
	s := &Sim{
		profiles: map[string][]byte{},
		rng:      rand.New(rand.NewSource(1)),
		Panel:    mat{}, Gamma: [3]float64{0.97, 1.01, 1.04}, Max: vec{930, 900, 1040}, Black: 0.04, Noise: 0.002,
	}
	// BT.2020 in, slightly rotated and desaturated colors out.
	s.Panel = to2020.mul(mat{{0.93, 0.03, 0.01}, {0.03, 0.96, 0.02}, {0.0, 0.03, 1.09}})
	orig := Profile{Description: "Windows HDR Calibration", Min: 0.055, Peak: 980, Full: 980, Matrix: identity,
		Primaries: [4][2]float64{{0.6943, 0.3008}, {0.2197, 0.7129}, {0.1504, 0.0684}, {0.3135, 0.3291}}}
	b, err := orig.Encode(time.Unix(0, 0))
	if err != nil {
		panic(err)
	}
	s.profiles[SimOriginal], s.current = b, SimOriginal
	s.load()
	return s
}

// NewSDRSim is the same with HDR off: a wide gamut monitor whose white is too
// blue, without a color profile.
func NewSDRSim() *Sim {
	s := NewSim()
	s.sdr, s.current, s.loaded, s.profiles = true, "", nil, map[string][]byte{}
	s.Gamma, s.Max, s.Black = [3]float64{2.35, 2.25, 2.1}, vec{285, 290, 330}, 0.25
	for c := range 3 { // about P3
		var rgb [3]float64
		rgb[c] = 1
		v := fromXYZ(colorsci.RGBToXYZ(rgb, colorsci.P3D65))
		for r := range 3 {
			s.Panel[r][c] = v[r]
		}
	}
	return s
}

// simSettings is how the pretend HDR monitor comes out of the box.
var simSettings = map[string]string{"HDR mode": "HDR 1000", "Brightness": "60", "Contrast": "50", "Red": "100", "Green": "100", "Blue": "100", "Color temperature": "Cool"}

// Adjust changes a setting, as a user would in the menu.
func (s *Sim) Adjust(setting, value string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.set == nil {
		s.set = maps.Clone(simSettings)
	}
	s.set[setting] = value
}

// Reset puts every setting back to how it came.
func (s *Sim) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.set = nil
}

// Settings is what the menu shows.
func (s *Sim) Settings() map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.set == nil {
		return maps.Clone(simSettings)
	}
	return maps.Clone(s.set)
}

// menu is what the settings do to the light of each channel, and to the most
// each can give. As it comes, they do nothing.
func (s *Sim) menu() (light, most vec) {
	light, most = vec{1, 1, 1}, vec{1, 1, 1}
	scale := func(v *vec, by ...float64) {
		for c := range v {
			v[c] *= by[c%len(by)]
		}
	}
	value := func(name string) float64 {
		v, err := strconv.ParseFloat(s.set[name], 64)
		if err != nil {
			v, _ = strconv.ParseFloat(simSettings[name], 64)
		}
		return v
	}
	if s.set == nil {
		return light, most
	}
	switch s.set["HDR mode"] {
	case "HDR_Game": // made to stand out
		scale(&light, 1.5, 1.45, 1.7)
	case "HDR_Movie": // dark and warm
		scale(&light, 0.72, 0.68, 0.55)
		scale(&most, 0.75)
	}
	switch s.set["Color temperature"] {
	case "Normal":
		scale(&light, 1, 0.98, 0.92)
	case "Warm":
		scale(&light, 1, 0.9, 0.7)
	}
	b := (20 + value("Brightness")) / 80
	scale(&light, b)
	scale(&most, b)
	scale(&light, math.Max(value("Contrast"), 1)/50)
	for c, name := range []string{"Red", "Green", "Blue"} {
		k := math.Pow(math.Max(value(name), 1)/100, 1.5)
		light[c] *= k
		most[c] *= k
	}
	return light, most
}

// load is Windows reading the default profile. It ignores a bad one.
func (s *Sim) load() {
	s.loaded = nil
	if b, ok := s.profiles[s.current]; ok && !s.Stubborn {
		if p, err := ParseProfile(b); err == nil && p.Full <= p.Peak {
			s.loaded = p
		}
	}
}

func (s *Sim) Displays() ([]Display, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := Display{Key: simKey, Name: "AORUS FV43U (demo)", HDR: true, Bits: 10, Min: 0.0516, Peak: 1037.5, Full: 800, Profile: s.current,
		Primaries: [4][2]float64{{0.6943, 0.3008}, {0.2197, 0.7129}, {0.1504, 0.0684}, {0.3135, 0.3291}}}
	d.HDR = !s.sdr
	if s.sdr {
		d.Min, d.Peak, d.Full = 0.5, 270, 270
	}
	if p := s.loaded; p != nil {
		d.Min, d.Peak, d.Full, d.Primaries = p.Min, p.Peak, p.Full, p.Primaries
	}
	if s.Dim > 0 {
		d.BuiltIn = true
		d.Min, d.Peak, d.Full = d.Min/s.Dim, d.Peak/s.Dim, d.Full/s.Dim
	}
	return []Display{d}, nil
}

func (s *Sim) ReadProfile(name string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if b, ok := s.profiles[name]; ok {
		return b, nil
	}
	return nil, fmt.Errorf("no such profile: %w", os.ErrNotExist)
}

func (s *Sim) Install(_, name string, data []byte) error {
	s.mu.Lock()
	s.profiles[name] = data
	s.mu.Unlock()
	return s.SetDefault(simKey, name)
}

func (s *Sim) SetDefault(_, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.profiles[name]; !ok {
		return fmt.Errorf("no such profile: %w", os.ErrNotExist)
	}
	s.current = name
	if !s.NeedsReload {
		s.load()
	}
	return nil
}

func (s *Sim) Remove(_, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.profiles, name)
	if s.current == name {
		s.current = ""
		s.load()
	}
	return nil
}

func (s *Sim) Reload(string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	return nil
}

// XYZ is what a perfect meter would read.
func (s *Sim) XYZ() colorsci.XYZ {
	s.mu.Lock()
	defer s.mu.Unlock()
	var v vec
	for c := range v {
		v[c] = float64(s.shown.RGB[c]) / maxCode
	}
	// How this mode turns signals into light and back, and what its red, green
	// and blue are.
	space, light, signal := to2020, colorsci.PQToNits, colorsci.NitsToPQ
	if s.sdr {
		space = fromSRGB
		light = func(v float64) float64 { return decode(GammaSRGB, v) }
		signal = func(l float64) float64 {
			if l <= 0.04045/12.92 {
				return l * 12.92
			}
			return 1.055*math.Pow(l, 1/2.4) - 0.055
		}
		if s.Plain22 {
			light = func(v float64) float64 { return decode(Gamma22, v) }
			signal = func(l float64) float64 { return math.Pow(l, 1/2.2) }
		}
	}
	if s.Dim > 0 {
		for c := range v {
			v[c] = signal(light(v[c]) * s.Dim)
		}
	}
	if p := s.loaded; p != nil {
		m := mat(p.Matrix)
		if s.Transposed {
			for r := range 3 {
				for c := range 3 {
					m[r][c] = p.Matrix[c][r]
				}
			}
		}
		var lin vec
		for c := range v {
			lin[c] = light(v[c])
		}
		lin = space.inverse().apply(m.apply(space.apply(lin)))
		for c := range v {
			v[c] = math.Min(signal(math.Max(lin[c], 0)), 1)
			if n := len(p.Curves[c]); n > 1 {
				at := v[c] * float64(n-1)
				i := min(int(at), n-2)
				f := at - float64(i)
				v[c] = p.Curves[c][i]*(1-f) + p.Curves[c][i+1]*f
			}
		}
	}
	var l vec
	own, most := s.menu()
	for c := range v {
		if s.sdr {
			l[c] = s.Max[c] * math.Pow(v[c], s.Gamma[c])
			continue
		}
		l[c] = 100 * math.Pow(colorsci.PQToNits(v[c])/100, s.Gamma[c])
		// Runs out of brightness softly, as monitors do.
		l[c] *= own[c]
		top := s.Max[c] * most[c]
		if s.Spreads {
			over := 2.0
			if s.loaded != nil {
				over = math.Max(s.loaded.Peak/s.Dim/930, 1)
			}
			x := math.Min(l[c]/top, over)
			l[c] = top * math.Min(x*(1+x/(over*over))/(1+x), 1)
			continue
		}
		l[c] = top * math.Pow(1-math.Exp(-math.Pow(l[c]/top, 4)), 0.25)
	}
	if s.Jump > 0 {
		top := math.Max(v[0], math.Max(v[1], v[2]))
		for c := range l {
			l[c] = 0.6 * colorsci.PQToNits(v[c])
			if s.Boost && top >= s.Jump {
				l[c] *= 1.3
			} else if !s.Boost && v[c] >= s.Jump {
				l[c] = s.Max[c]
			}
			l[c] = math.Min(l[c], s.Max[c])
		}
	}
	if s.shown.Kind == Full {
		for c := range l {
			l[c] *= 0.8
		}
	}
	if s.Dimming > 0 { // the light behind follows the brightest channel
		dim := 1 - math.Exp(-math.Max(l[0], math.Max(l[1], l[2]))/s.Dimming)
		for c := range l {
			l[c] *= dim
		}
	}
	if s.bright {
		for c := range l {
			l[c] *= 1 - s.Lasting
		}
	}
	out := s.Panel.apply(l)
	k := 1 + s.Noise*s.rng.NormFloat64()
	white := colorsci.D65(s.Black)
	for c, b := range []float64{white.X, white.Y, white.Z} {
		out[c] = math.Max(out[c]+b, 0) * k * (1 + s.Noise/2*s.rng.NormFloat64())
	}
	return toXYZ(out)
}

func (s *Sim) Open(string) (Screen, error) { return simScreen{s}, nil }

type simScreen struct{ s *Sim }

func (w simScreen) Place() error {
	w.s.mu.Lock()
	w.s.bright = true // the square is
	w.s.mu.Unlock()
	return nil
}
func (w simScreen) Show(p Patch, _ float64) error {
	w.s.mu.Lock()
	w.s.shown = p
	if top := max(p.RGB[0], p.RGB[1], p.RGB[2]); top > 520 {
		w.s.bright = true
	} else if top < 450 {
		w.s.bright = false
	}
	f := w.s.OnShow
	w.s.mu.Unlock()
	if f != nil {
		f(p)
	}
	return nil
}
func (w simScreen) Check() error { return nil }
func (w simScreen) Close()       {}

// SimMeter reads the pretend monitor.
type SimMeter struct {
	Sim   *Sim
	Delay time.Duration
}

// Read implements meter.Meter.
func (m SimMeter) Read(ctx context.Context) (meter.Reading, error) {
	select {
	case <-time.After(m.Delay):
	case <-ctx.Done():
		return meter.Reading{}, ctx.Err()
	}
	return meter.Reading{XYZ: m.Sim.XYZ(), Raw: "(simulated)", Time: time.Now()}, nil
}

// Describe implements meter.Meter.
func (m SimMeter) Describe() string { return "Simulated meter and monitor (demo mode)" }

// Close implements meter.Meter.
func (m SimMeter) Close() error { return nil }
