package patterns

import (
	"fmt"
	"math"

	"github.com/danvanton/easy-calibrate/internal/colorsci"
)

// ColorWhite is the gray reference patch of the color set. Colors are scored
// against its measured luminance, so tracking errors (which the color controls
// can't fix) don't count as color errors.
const ColorWhite = "White"

// ColorNames are the colors that are calibrated, in the order they're done:
// secondaries are mixes of the primaries, so they come last.
var ColorNames = []string{"Red", "Green", "Blue", "Cyan", "Magenta", "Yellow"}

var colorRGB = map[string][3]float64{
	ColorWhite: {1, 1, 1},
	"Red":      {1, 0, 0},
	"Green":    {0, 1, 0},
	"Blue":     {0, 0, 1},
	"Cyan":     {0, 1, 1},
	"Magenta":  {1, 0, 1},
	"Yellow":   {1, 1, 0},
}

// ColorLevel is the stimulus of the color patches in percent: 75 % for SDR,
// and 50 % PQ (about 92 nits, normal scene brightness) for HDR10. Both stay
// clear of clipping and tone mapping.
func ColorLevel(f Format) float64 {
	if f == HDR10 {
		return 50
	}
	return 75
}

// Colors returns the color set: the white reference, then the six colors at
// full saturation (Rec.709 for SDR; P3 inside Rec.2020 for HDR10, since no TV
// covers all of Rec.2020). start is the first file number.
func Colors(f Format, start int) []Patch {
	var out []Patch
	for i, name := range append([]string{ColorWhite}, ColorNames...) {
		out = append(out, newColorPatch(f, start+i, name))
	}
	return out
}

func newColorPatch(f Format, index int, name string) Patch {
	level := ColorLevel(f)
	y, cb, cr := encodeColor(f, colorRGB[name], level/100)
	label := fmt.Sprintf("%s %s%%", name, trimFloat(level))
	return Patch{
		Index: index, Level: level, Code10: y, Cb10: cb, Cr10: cr, Color: name,
		Name:   label,
		File:   fmt.Sprintf("%02d - %s color %s.mp4", index, f.Label(), label),
		Title:  fmt.Sprintf("Easy Calibrate %s %02d - color %s", f.Label(), index, label),
		Format: f,
		Signal: level / 100,
		Rel:    decodeColor(f, y, cb, cr, level/100),
	}
}

// lumaCoef returns Kr and Kb of the non-constant luminance Y'CbCr matrix.
func lumaCoef(f Format) (kr, kb float64) {
	if f == HDR10 {
		return 0.2627, 0.0593 // BT.2020
	}
	return 0.2126, 0.0722 // BT.709
}

// encodeColor turns a full-saturation color into 10-bit limited range Y'CbCr.
func encodeColor(f Format, rgb [3]float64, signal float64) (y, cb, cr int) {
	var e [3]float64 // non-linear R'G'B'
	if f == HDR10 {
		white := colorsci.PQToNits(signal)
		lin := colorsci.XYZToRGB(colorsci.RGBToXYZ(rgb, colorsci.P3D65), colorsci.Rec2020)
		for i, v := range lin {
			e[i] = colorsci.NitsToPQ(math.Max(v, 0) * white)
		}
	} else {
		for i, v := range rgb {
			e[i] = v * signal
		}
	}
	kr, kb := lumaCoef(f)
	yy := kr*e[0] + (1-kr-kb)*e[1] + kb*e[2]
	round := func(v float64) int { return int(math.Round(v)) }
	return round(64 + 876*yy),
		round(512 + 896*(e[2]-yy)/(2*(1-kb))),
		round(512 + 896*(e[0]-yy)/(2*(1-kr)))
}

// decodeColor is the color a perfect display shows for the rounded codes,
// relative to white at the same signal level. Working back from the codes
// keeps 10-bit rounding out of the measured error.
func decodeColor(f Format, y, cb, cr int, signal float64) colorsci.XYZ {
	kr, kb := lumaCoef(f)
	yy := float64(y-64) / 876
	b := yy + 2*(1-kb)*float64(cb-512)/896
	r := yy + 2*(1-kr)*float64(cr-512)/896
	g := (yy - kr*r - kb*b) / (1 - kr - kb)
	rgb := [3]float64{r, g, b}
	gamut := colorsci.Rec709
	for i, v := range rgb {
		v = math.Max(v, 0)
		if f == HDR10 {
			rgb[i] = colorsci.PQToNits(v) / colorsci.PQToNits(signal)
		} else {
			rgb[i] = math.Pow(v/signal, 2.4)
		}
	}
	if f == HDR10 {
		gamut = colorsci.Rec2020
	}
	return colorsci.RGBToXYZ(rgb, gamut)
}
