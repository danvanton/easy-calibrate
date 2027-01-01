package hdr

import (
	"strconv"
	"strings"

	"github.com/danvanton/easy-calibrate/internal/colorsci"
)

type vec [3]float64

// mat is a 3x3 matrix, by row.
type mat [3][3]float64

var identity = mat{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}}

// to2020 turns linear BT.2020 RGB into XYZ.
var to2020 = func() (m mat) {
	for c := range 3 {
		var rgb [3]float64
		rgb[c] = 1
		v := fromXYZ(colorsci.RGBToXYZ(rgb, colorsci.Rec2020))
		for r := range 3 {
			m[r][c] = v[r]
		}
	}
	return m
}()

func toXYZ(v vec) colorsci.XYZ   { return colorsci.XYZ{X: v[0], Y: v[1], Z: v[2]} }
func fromXYZ(c colorsci.XYZ) vec { return vec{c.X, c.Y, c.Z} }

func (m mat) apply(v vec) (out vec) {
	for r := range 3 {
		out[r] = m[r][0]*v[0] + m[r][1]*v[1] + m[r][2]*v[2]
	}
	return out
}

func (m mat) mul(n mat) (out mat) {
	for r := range 3 {
		for c := range 3 {
			out[r][c] = m[r][0]*n[0][c] + m[r][1]*n[1][c] + m[r][2]*n[2][c]
		}
	}
	return out
}

func (m mat) col(c int) vec { return vec{m[0][c], m[1][c], m[2][c]} }

// scaleCols multiplies each column, which is m times a diagonal matrix.
func (m mat) scaleCols(s vec) mat {
	for r := range 3 {
		for c := range 3 {
			m[r][c] *= s[c]
		}
	}
	return m
}

func (m mat) det() float64 {
	return m[0][0]*(m[1][1]*m[2][2]-m[1][2]*m[2][1]) -
		m[0][1]*(m[1][0]*m[2][2]-m[1][2]*m[2][0]) +
		m[0][2]*(m[1][0]*m[2][1]-m[1][1]*m[2][0])
}

// inverse is only for matrices known to have one; see det.
func (m mat) inverse() (out mat) {
	d := m.det()
	for r := range 3 {
		for c := range 3 {
			a, b := (c+1)%3, (c+2)%3
			e, f := (r+1)%3, (r+2)%3
			out[r][c] = (m[a][e]*m[b][f] - m[a][f]*m[b][e]) / d
		}
	}
	return out
}

func trim(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
func lower(s string) string { return strings.ToLower(s) }
