// Package hdr calibrates a computer monitor in HDR on Windows. Most monitors
// lock their own color controls in HDR, so the correction goes into a Windows
// HDR color profile instead: a matrix and three curves that the graphics card
// applies to everything on the screen, games included.
//
// The app shows HDR10 patterns in a window of its own, because what a browser
// shows in HDR depends on the browser. It measures them, works out the
// correction (model.go), writes the profile (profile.go), has Windows load it
// and measures again (run.go). With HDR off it does the same for SDR (sdr.go).
package hdr

import (
	"errors"
	"math"

	"github.com/danvanton/easy-calibrate/internal/colorsci"
)

// Display is a monitor as Windows sees it now.
type Display struct {
	Key  string `json:"key"`  // stays the same between restarts
	Name string `json:"name"` // "AORUS FV43U"
	HDR  bool   `json:"hdr"`  // HDR is on
	// BuiltIn: a laptop's own screen, which has no menu of its own.
	BuiltIn bool `json:"builtIn,omitempty"`
	Auto    bool `json:"auto"` // Windows manages the colors of SDR apps on it
	Bits    int  `json:"bits"` // per color, as sent to the monitor

	// What Windows tells games the monitor can do. It comes from the active
	// profile, or from the monitor itself without a valid one.
	Min  float64 `json:"min"`
	Peak float64 `json:"peak"`
	Full float64 `json:"full"` // brightest full white screen
	// Chromaticities of red, green, blue and white.
	Primaries [4][2]float64 `json:"primaries"`

	Profile string `json:"profile"` // file name of the default profile for HDR (or SDR), "" for none

	// dim is what Windows multiplies the light with before the profile's
	// corrections: see dim.go. 0 if it can't be told.
	dim float64
}

// System is what the calibration needs from the operating system. Windows is
// the real one and Sim the demo.
type System interface {
	Displays() ([]Display, error)
	// Open shows the pattern window on a display.
	Open(key string) (Screen, error)
	// ReadProfile returns an installed profile's bytes.
	ReadProfile(name string) ([]byte, error)
	// Install adds a profile to Windows and makes it the display's default.
	Install(key, name string, data []byte) error
	// SetDefault makes an installed profile the display's default.
	SetDefault(key, name string) error
	// Remove takes a profile off the display and deletes its installed copy.
	Remove(key, name string) error
	// Reload switches HDR off and on, or on and off, which makes Windows read
	// the profile again.
	Reload(key string) error
}

// Screen is the pattern window.
type Screen interface {
	// Place shows a square to put the meter on, and nothing around it.
	Place() error
	// Show fills the screen with black and the patch in the middle. progress
	// (0 to 1) is drawn as a dim line at the bottom edge.
	Show(p Patch, progress float64) error
	// Check says whether the patch is still up: ErrStopped after a click on
	// the window, another error if something covers it.
	Check() error
	Close()
}

// ErrStopped means the user clicked the patterns to stop.
var ErrStopped = errors.New("stopped")

// errNoReload is returned by Reload for a monitor without HDR.
var errNoReload = errors.New("the monitor has no HDR to switch on for a moment")

// ErrUnsupported is returned by everything on systems other than Windows.
var ErrUnsupported = errors.New("this needs Windows 11, because the correction is a Windows color profile")

// Patch is one HDR10 pattern.
type Patch struct {
	Kind   string  `json:"kind"`            // gray, color, sum, full or top
	Name   string  `json:"name"`            // "50% gray"
	Level  float64 `json:"level"`           // percent of the HDR10 signal
	Color  string  `json:"color,omitempty"` // "" for grays
	RGB    [3]int  `json:"rgb"`             // 10-bit full range, PQ, BT.2020
	Window float64 `json:"window"`          // share of the screen's area
	// Repeat: only there to compare, or to lead up to the next patch.
	Repeat bool `json:"repeat,omitempty"`
}

// The kinds of patch.
const (
	Gray  = "gray"
	Color = "color"
	Sum   = "sum"  // red, green and blue at a high level, which should add up to white
	Full  = "full" // white over the whole screen
	Top   = "top"  // a try at the brightest neutral white (top.go)
	Near  = "near" // a try at a neutral white a little darker than that
)

const maxCode = 1023

// Target is the light the patch asks for, in nits.
func (p Patch) Target() colorsci.XYZ {
	var l vec
	for i, c := range p.RGB {
		l[i] = colorsci.PQToNits(float64(c) / maxCode)
	}
	return toXYZ(to2020.apply(l))
}

// refLevel is the gray everything is pinned to: about 100 nits, well inside
// what every HDR monitor and meter can do.
const refLevel = 50

// colorNits is the white that the color patches are parts of.
var colorNits = colorsci.PQToNits(math.Round(refLevel*maxCode/100.0) / maxCode)

// patchWindow is the patch's share of the screen. Bigger ones make monitors dim.
const patchWindow = 0.10

func gray(level float64) Patch {
	c := int(math.Round(level / 100 * maxCode))
	return Patch{Kind: Gray, Name: trim(level) + "% gray", Level: level, RGB: [3]int{c, c, c}, Window: patchWindow}
}

func again(p Patch) Patch {
	p.Repeat = true
	return p
}

var colorParts = []struct {
	name string
	rgb  [3]float64
}{
	{"Red", [3]float64{1, 0, 0}}, {"Green", [3]float64{0, 1, 0}}, {"Blue", [3]float64{0, 0, 1}},
	{"Cyan", [3]float64{0, 1, 1}}, {"Magenta", [3]float64{1, 0, 1}}, {"Yellow", [3]float64{1, 1, 0}},
}

func colorPatch(kind, name string, rgb [3]float64, g colorsci.Gamut, nits float64) Patch {
	lin := to2020.inverse().apply(fromXYZ(colorsci.RGBToXYZ(rgb, g)))
	p := Patch{Kind: kind, Name: name, Color: name, Level: refLevel, Window: patchWindow}
	for i, v := range lin {
		p.RGB[i] = int(math.Round(colorsci.NitsToPQ(math.Max(v, 0)*nits) * maxCode))
	}
	return p
}

// Plan is everything measured before correcting: gray steps from black up,
// closer together where monitors start to run out of brightness, and colors.
// The reference gray comes back at the start, middle and end to catch drift.
//
// With local dimming, a patch can come out darker after a brighter one than
// after a darker one (18 % on an AORUS FV43U). So everything the correction is
// worked out from follows something darker or about as bright: the grays go up,
// and a dark gray comes before the colors.
func Plan() []Patch {
	out := []Patch{again(gray(refLevel)), gray(0)}
	for _, l := range []float64{10, 15, 20, 25, 30, 35, 40, 45, 50, 55, 60, 62.5, 65, 67.5, 70, 72.5, 75, 80, 90, 100} {
		out = append(out, gray(l))
	}
	out = append(out, Patch{Kind: Full, Name: "Full white", Level: 100, RGB: [3]int{maxCode, maxCode, maxCode}, Window: 1}, again(gray(refLevel)), again(gray(leadLevel)))
	for _, c := range colorParts {
		out = append(out, colorPatch(Color, c.name, c.rgb, colorsci.Rec709, colorNits))
	}
	out = append(out, strongColors()...)
	bright := colorsci.PQToNits(math.Round(sumLevel*maxCode/100.0) / maxCode)
	for _, c := range colorParts[:3] {
		p := colorPatch(Sum, c.name, c.rgb, colorsci.Rec709, bright)
		p.Name, p.Level = "Bright "+lower(c.name), sumLevel
		out = append(out, p)
	}
	return append(out, again(gray(refLevel)))
}

// leadLevel is the gray shown before the colors.
const leadLevel = 30

// sumLevel is the gray (about 400 nits) that the Sum patches add up to.
const sumLevel = 65

// strongColors are P3 primaries, which are more saturated than the colors the
// correction is worked out from.
func strongColors() []Patch {
	var out []Patch
	for _, c := range colorParts[:3] {
		p := colorPatch(Color, "Strong "+lower(c.name), c.rgb, colorsci.P3D65, colorNits)
		out = append(out, p)
	}
	return out
}

// CheckPlan is what is measured again with the correction on.
func CheckPlan() []Patch {
	var out []Patch
	for _, l := range []float64{0, 10, 15, 20, 30, 40, 50, 60, 65, 70, 75, 100} {
		out = append(out, gray(l))
	}
	out = append(out, again(gray(leadLevel)))
	for _, c := range colorParts {
		out = append(out, colorPatch(Color, c.name, c.rgb, colorsci.Rec709, colorNits))
	}
	return append(out, strongColors()...)
}
