package hdr

import (
	"math"

	"github.com/danvanton/easy-calibrate/internal/colorsci"
)

// On a laptop's own screen in HDR, Windows controls the brightness by dimming
// the picture. It then tells programs that the screen can do that much more:
// with a profile for 1280 nits it says 2001 at 90 % brightness and 1536 at
// 100 % (ASUS Zenbook Q539ZD). So what it says can't be compared with the
// profile directly, and the profile's curves get a picture that is dimmed
// already.

// dims says whether Windows may dim the picture on a display.
func (d Display) dims() bool { return d.BuiltIn && d.HDR }

// dimWith is the dimming if Windows uses a profile on the display, or 0 if
// what it says about the brightness doesn't fit that.
func (d Display) dimWith(p *Profile) float64 {
	k := p.Peak / d.Peak
	if !(k > 0.02 && k < 6) || !(math.Abs(d.Full*k-p.Full) <= 0.01*p.Full) {
		return 0
	}
	return k
}

// uses says whether Windows now uses a profile, going by what it says about
// the brightness. d is the display before the change.
func (d Display) uses(p *Profile, now Display) bool {
	if d.dim > 0 && math.Abs(now.Peak*d.dim-p.Peak) < 1 && math.Abs(now.Full*d.dim-p.Full) < 1 {
		return true
	}
	changed := now.Peak != d.Peak || now.Full != d.Full
	return d.dims() && changed && now.dimWith(p) > 0
}

// dimmed is the correction for a picture that Windows dims to now of its
// light. The readings it was worked out from were dimmed to then.
func (c *Correction) dimmed(then, now float64) *Correction {
	if then == 1 && now == 1 {
		return c
	}
	out := *c
	out.Peak, out.Full = c.Peak*now, c.Full*now
	for i, curve := range c.Curves {
		if len(curve) < 2 {
			curve = []float64{0, 1}
		}
		out.Curves[i] = make([]float64, curveSize)
		for j := range out.Curves[i] {
			asked := colorsci.NitsToPQ(math.Min(colorsci.PQToNits(float64(j)/(curveSize-1))/now, 10000))
			at := asked * float64(len(curve)-1)
			n := min(int(at), len(curve)-2)
			f := at - float64(n)
			v := colorsci.NitsToPQ(colorsci.PQToNits(curve[n]*(1-f)+curve[n+1]*f) * then)
			if j > 0 {
				v = math.Max(v, out.Curves[i][j-1])
			}
			out.Curves[i][j] = math.Min(math.Max(v, 0), 1)
		}
	}
	return &out
}
