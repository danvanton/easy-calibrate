// Package colorsci holds the small amount of color math Easy Calibrate needs:
// XYZ and xyY conversion, CIELAB, delta E 2000, correlated color temperature,
// RGB balance, and the target curves (BT.1886, power gamma, SMPTE ST 2084 PQ).
package colorsci

import "math"

// XYZ is a CIE 1931 tristimulus value. Y is luminance in cd/m² (nits) when it
// comes from a meter in emissive mode.
type XYZ struct{ X, Y, Z float64 }

// Lab is a CIELAB value.
type Lab struct{ L, A, B float64 }

// D65 chromaticity, the white point for Rec.709, Rec.2020 and P3-D65.
const (
	D65x = 0.3127
	D65y = 0.3290
)

// FromxyY converts chromaticity plus luminance to XYZ.
func FromxyY(x, y, Y float64) XYZ {
	if y == 0 {
		return XYZ{}
	}
	return XYZ{X: x * Y / y, Y: Y, Z: (1 - x - y) * Y / y}
}

// D65 returns the D65 white at luminance Y.
func D65(Y float64) XYZ { return FromxyY(D65x, D65y, Y) }

// Chromaticity returns x, y. It returns D65 for a zero reading.
func (c XYZ) Chromaticity() (x, y float64) {
	s := c.X + c.Y + c.Z
	if s <= 0 {
		return D65x, D65y
	}
	return c.X / s, c.Y / s
}

// Scale multiplies all three components by k.
func (c XYZ) Scale(k float64) XYZ { return XYZ{c.X * k, c.Y * k, c.Z * k} }

// ToLab converts to CIELAB relative to the given reference white.
func ToLab(c, white XYZ) Lab {
	f := func(t float64) float64 {
		const e = 216.0 / 24389.0
		const k = 24389.0 / 27.0
		if t > e {
			return math.Cbrt(t)
		}
		return (k*t + 16) / 116
	}
	fx, fy, fz := f(c.X/white.X), f(c.Y/white.Y), f(c.Z/white.Z)
	return Lab{L: 116*fy - 16, A: 500 * (fx - fy), B: 200 * (fy - fz)}
}

// DeltaE2000 is the CIEDE2000 color difference (kL = kC = kH = 1).
func DeltaE2000(a, b Lab) float64 {
	rad := math.Pi / 180
	c1 := math.Hypot(a.A, a.B)
	c2 := math.Hypot(b.A, b.B)
	cm := (c1 + c2) / 2
	cm7 := math.Pow(cm, 7)
	g := 0.5 * (1 - math.Sqrt(cm7/(cm7+math.Pow(25, 7))))
	a1p := (1 + g) * a.A
	a2p := (1 + g) * b.A
	c1p := math.Hypot(a1p, a.B)
	c2p := math.Hypot(a2p, b.B)
	hp := func(bb, ap float64) float64 {
		if bb == 0 && ap == 0 {
			return 0
		}
		h := math.Atan2(bb, ap) / rad
		if h < 0 {
			h += 360
		}
		return h
	}
	h1p := hp(a.B, a1p)
	h2p := hp(b.B, a2p)

	dLp := b.L - a.L
	dCp := c2p - c1p
	var dhp float64
	switch {
	case c1p*c2p == 0:
		dhp = 0
	case math.Abs(h2p-h1p) <= 180:
		dhp = h2p - h1p
	case h2p-h1p > 180:
		dhp = h2p - h1p - 360
	default:
		dhp = h2p - h1p + 360
	}
	dHp := 2 * math.Sqrt(c1p*c2p) * math.Sin(dhp/2*rad)

	lpm := (a.L + b.L) / 2
	cpm := (c1p + c2p) / 2
	var hpm float64
	switch {
	case c1p*c2p == 0:
		hpm = h1p + h2p
	case math.Abs(h1p-h2p) <= 180:
		hpm = (h1p + h2p) / 2
	case h1p+h2p < 360:
		hpm = (h1p + h2p + 360) / 2
	default:
		hpm = (h1p + h2p - 360) / 2
	}
	t := 1 - 0.17*math.Cos((hpm-30)*rad) + 0.24*math.Cos(2*hpm*rad) +
		0.32*math.Cos((3*hpm+6)*rad) - 0.20*math.Cos((4*hpm-63)*rad)
	dTheta := 30 * math.Exp(-math.Pow((hpm-275)/25, 2))
	cpm7 := math.Pow(cpm, 7)
	rc := 2 * math.Sqrt(cpm7/(cpm7+math.Pow(25, 7)))
	sl := 1 + 0.015*math.Pow(lpm-50, 2)/math.Sqrt(20+math.Pow(lpm-50, 2))
	sc := 1 + 0.045*cpm
	sh := 1 + 0.015*cpm*t
	rt := -math.Sin(2*dTheta*rad) * rc
	return math.Sqrt(math.Pow(dLp/sl, 2) + math.Pow(dCp/sc, 2) + math.Pow(dHp/sh, 2) +
		rt*(dCp/sc)*(dHp/sh))
}

// GrayDeltaE2000 is the white balance error of a gray reading scored as if
// it were the display's white (L* = 100). GrayDeltaE2000Ref with the
// measured peak white is what the guidance uses.
func GrayDeltaE2000(c XYZ) float64 { return GrayDeltaE2000Ref(c, c.Y) }

// GrayDeltaE2000Ref is the white balance error of a gray reading, scored the
// way Calman and HCFR do: CIELAB relative to the display's peak white (whiteY
// nits, D65), comparing the reading with D65 at the reading's own luminance.
// Dark grays get a lower L* and so smaller numbers for the same tint.
// Leaving luminance out makes it the error that the Gain and Offset controls
// fix; luminance tracking is reported separately. A whiteY of 0 or less (no
// white reading yet) falls back to the reading's own luminance.
func GrayDeltaE2000Ref(c XYZ, whiteY float64) float64 {
	if c.Y <= 0 {
		return 0
	}
	if whiteY <= 0 {
		whiteY = c.Y
	}
	white := D65(whiteY)
	return DeltaE2000(ToLab(D65(c.Y), white), ToLab(c, white))
}

// CCT is the correlated color temperature in kelvin (McCamy's approximation,
// good to a few kelvin near the daylight locus, which is where grays live).
func CCT(c XYZ) float64 {
	x, y := c.Chromaticity()
	n := (x - 0.3320) / (0.1858 - y)
	return 449*n*n*n + 3525*n*n + 6823.3*n + 5520.33
}

// Gamut selects the RGB primaries used to express RGB balance.
type Gamut int

const (
	Rec709 Gamut = iota
	Rec2020
	P3D65 // RGBToXYZ only: HDR color patterns are P3 colors inside Rec.2020
)

// XYZ to linear RGB matrices (D65 white).
var toRGB = map[Gamut][3][3]float64{
	Rec709: {
		{3.2409699419, -1.5373831776, -0.4986107603},
		{-0.9692436363, 1.8759675015, 0.0415550574},
		{0.0556300797, -0.2039769589, 1.0569715142},
	},
	Rec2020: {
		{1.7166511880, -0.3556707838, -0.2533662814},
		{-0.6666843518, 1.6164812366, 0.0157685458},
		{0.0176398574, -0.0427706133, 0.9421031212},
	},
}

// Balance is the RGB balance of a gray reading in percent. A perfect D65 gray
// is 100/100/100 at any luminance.
type Balance struct{ R, G, B float64 }

// RGBBalance expresses a gray reading as linear R, G, B relative to its
// luminance, in percent.
func RGBBalance(c XYZ, g Gamut) Balance {
	if c.Y <= 0 {
		return Balance{100, 100, 100}
	}
	m := toRGB[g]
	n := c.Scale(1 / c.Y)
	return Balance{
		R: 100 * (m[0][0]*n.X + m[0][1]*n.Y + m[0][2]*n.Z),
		G: 100 * (m[1][0]*n.X + m[1][1]*n.Y + m[1][2]*n.Z),
		B: 100 * (m[2][0]*n.X + m[2][1]*n.Y + m[2][2]*n.Z),
	}
}

// PQ constants (SMPTE ST 2084).
const (
	pqM1 = 2610.0 / 16384
	pqM2 = 2523.0 / 4096 * 128
	pqC1 = 3424.0 / 4096
	pqC2 = 2413.0 / 4096 * 32
	pqC3 = 2392.0 / 4096 * 32
)

// PQToNits converts a normalized PQ signal (0..1) to luminance in nits.
func PQToNits(e float64) float64 {
	if e <= 0 {
		return 0
	}
	p := math.Pow(e, 1/pqM2)
	num := math.Max(p-pqC1, 0)
	return 10000 * math.Pow(num/(pqC2-pqC3*p), 1/pqM1)
}

// NitsToPQ is the inverse of PQToNits.
func NitsToPQ(nits float64) float64 {
	if nits <= 0 {
		return 0
	}
	y := math.Pow(nits/10000, pqM1)
	return math.Pow((pqC1+pqC2*y)/(1+pqC3*y), pqM2)
}

// BT1886 returns the BT.1886 luminance for normalized signal v, given the
// display's white and black luminance.
func BT1886(v, white, black float64) float64 {
	const g = 2.4
	if white <= black { // readings of the wrong pattern; the formula gives NaN
		return white
	}
	lw := math.Pow(white, 1/g)
	lb := math.Pow(math.Max(black, 0), 1/g)
	a := math.Pow(lw-lb, g)
	b := lb / (lw - lb)
	return a * math.Pow(math.Max(v+b, 0), g)
}

// PowerGamma returns the luminance for a plain power-law gamma between the
// display's black and white.
func PowerGamma(v, gamma, white, black float64) float64 {
	return black + (white-black)*math.Pow(math.Max(v, 0), gamma)
}

// FromLab is the inverse of ToLab.
func FromLab(l Lab, white XYZ) XYZ {
	inv := func(f float64) float64 {
		const e = 216.0 / 24389.0
		const k = 24389.0 / 27.0
		if t := f * f * f; t > e {
			return t
		}
		return (116*f - 16) / k
	}
	fy := (l.L + 16) / 116
	return XYZ{X: white.X * inv(fy+l.A/500), Y: white.Y * inv(fy), Z: white.Z * inv(fy-l.B/200)}
}

// LCh is CIELAB in cylindrical form: lightness, chroma and hue angle in
// degrees (0 to 360).
type LCh struct{ L, C, H float64 }

// LCh converts to cylindrical form.
func (l Lab) LCh() LCh {
	h := math.Atan2(l.B, l.A) * 180 / math.Pi
	if h < 0 {
		h += 360
	}
	return LCh{L: l.L, C: math.Hypot(l.A, l.B), H: h}
}

// Lab converts back from cylindrical form.
func (c LCh) Lab() Lab {
	r := c.H * math.Pi / 180
	return Lab{L: c.L, A: c.C * math.Cos(r), B: c.C * math.Sin(r)}
}

// HueDiff is the signed angle from b to a in degrees, -180 to 180.
func HueDiff(a, b float64) float64 {
	d := math.Mod(a-b, 360)
	if d > 180 {
		d -= 360
	} else if d <= -180 {
		d += 360
	}
	return d
}

// rgbXYZ holds the XYZ of each full-drive primary, scaled so that R+G+B is
// D65 white at Y = 1.
var rgbXYZ = map[Gamut][3]XYZ{
	Rec709:  {FromxyY(0.640, 0.330, 0.2126390), FromxyY(0.300, 0.600, 0.7151687), FromxyY(0.150, 0.060, 0.0721923)},
	Rec2020: {FromxyY(0.708, 0.292, 0.2627002), FromxyY(0.170, 0.797, 0.6779981), FromxyY(0.131, 0.046, 0.0593017)},
	P3D65:   {FromxyY(0.680, 0.320, 0.2289746), FromxyY(0.265, 0.690, 0.6917385), FromxyY(0.150, 0.060, 0.0792869)},
}

// RGBToXYZ converts linear RGB (1,1,1 = D65 white at Y = 1) to XYZ.
func RGBToXYZ(rgb [3]float64, g Gamut) XYZ {
	var out XYZ
	for i, p := range rgbXYZ[g] {
		out.X += rgb[i] * p.X
		out.Y += rgb[i] * p.Y
		out.Z += rgb[i] * p.Z
	}
	return out
}

// XYZToRGB converts XYZ to linear RGB. Only Rec709 and Rec2020 are supported.
func XYZToRGB(c XYZ, g Gamut) [3]float64 {
	m := toRGB[g]
	var out [3]float64
	for i := range out {
		out[i] = m[i][0]*c.X + m[i][1]*c.Y + m[i][2]*c.Z
	}
	return out
}
