package patterns

import (
	"math"

	"github.com/danvanton/easy-calibrate/internal/colorsci"
)

// OnScreen turns a plan into one the app shows itself, on a computer monitor:
// full-range 8-bit sRGB instead of video files. Rounding to 8 bits moves a
// gray by up to 0.2 %, so Signal is what is really shown, not the nominal
// level. SDR only.
func OnScreen(plan []Patch) []Patch {
	out := make([]Patch, len(plan))
	for i, p := range plan {
		v := int(math.Round(255 * p.Level / 100))
		p.Signal = float64(v) / 255
		p.RGB = &[3]int{v, v, v}
		p.File, p.Title = p.Name, p.Name // there is no file, so messages use the name
		if c, ok := colorRGB[p.Color]; ok {
			for ch := range c {
				p.RGB[ch] = int(c[ch]) * v
			}
			p.Rel = colorsci.RGBToXYZ(c, colorsci.Rec709)
		}
		out[i] = p
	}
	return out
}
