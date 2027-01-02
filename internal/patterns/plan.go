// Package patterns defines the measurement plan (which gray and color patches,
// in which order) and writes pattern video files for a USB stick, to be played in the
// TV's own media player.
package patterns

import (
	"fmt"
	"math"
	"strings"

	"github.com/danvanton/easy-calibrate/internal/colorsci"
)

// Format is the signal type the patterns are encoded for.
type Format string

const (
	SDR   Format = "sdr"
	HDR10 Format = "hdr10"
)

// ParseFormat accepts "sdr" or "hdr10" in any case.
func ParseFormat(s string) (Format, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "sdr":
		return SDR, nil
	case "hdr10", "hdr":
		return HDR10, nil
	}
	return "", fmt.Errorf("unknown format %q (want sdr or hdr10)", s)
}

// Label is the human name of a format.
func (f Format) Label() string {
	if f == HDR10 {
		return "HDR10"
	}
	return "SDR"
}

// Patch is one pattern: a gray step, or a color.
type Patch struct {
	Index  int     `json:"index"`  // 1-based position in the plan, also the file number
	Level  float64 `json:"level"`  // stimulus in percent of full signal, 0..100
	Code10 int     `json:"code10"` // 10-bit limited range code value (64 = black, 940 = white)
	Name   string  `json:"name"`   // "80% gray"
	File   string  `json:"file"`   // file name on the USB stick
	Title  string  `json:"title"`  // unique title embedded in the file
	Format Format  `json:"format"` //
	Signal float64 `json:"signal"` // normalized non-linear signal 0..1

	// RGB is the full-range 8-bit color, for patterns the app shows itself.
	RGB *[3]int `json:"rgb,omitempty"`

	// Color is "" for gray steps, otherwise White, Red, Green... (see Colors).
	Color string `json:"color,omitempty"`
	Cb10  int    `json:"cb10"` // 10-bit chroma code values, 512 = neutral
	Cr10  int    `json:"cr10"`
	// Rel is the color the codes ask for, relative to the White color patch
	// at Y = 1. Only set for color patches.
	Rel colorsci.XYZ `json:"rel"`
}

// Code10 converts a stimulus percentage to a 10-bit limited range code value.
func Code10(level float64) int {
	return int(math.Round(64 + 876*level/100))
}

// Grayscale returns a gray plan in steps of stepPct percent (10 or 5),
// ordered from black to white.
func Grayscale(f Format, stepPct float64) []Patch {
	if stepPct <= 0 {
		stepPct = 10
	}
	var out []Patch
	n := int(math.Round(100 / stepPct))
	for i := 0; i <= n; i++ {
		lvl := math.Min(100, float64(i)*stepPct)
		out = append(out, NewPatch(f, i+1, lvl))
	}
	return out
}

// NewPatch builds a single patch with its file name and title. TVs cut long
// names off, so what tells the files apart comes first.
func NewPatch(f Format, index int, level float64) Patch {
	code := Code10(level)
	name := fmt.Sprintf("%s%% gray", trimFloat(level))
	return Patch{
		Index:  index,
		Level:  level,
		Code10: code,
		Name:   name,
		File:   fmt.Sprintf("%02d %s %s (C%d).mp4", index, name, f.Label(), code),
		Title:  fmt.Sprintf("%02d %s %s (C%d), Easy Calibrate", index, name, f.Label(), code),
		Format: f,
		Signal: float64(code-64) / 876,
		Cb10:   512,
		Cr10:   512,
	}
}

// Find returns the patch nearest to the given level.
func Find(plan []Patch, level float64) (Patch, bool) {
	best, ok := Patch{}, false
	for _, p := range plan {
		if !ok || math.Abs(p.Level-level) < math.Abs(best.Level-level) {
			best, ok = p, true
		}
	}
	return best, ok
}

func trimFloat(v float64) string {
	s := fmt.Sprintf("%.1f", v)
	return strings.TrimSuffix(s, ".0")
}
