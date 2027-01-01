package hdr

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"time"
	"unicode/utf16"
)

// Profile is what goes into, or was read from, a Windows HDR color profile:
// an ICC display profile with Microsoft's MHC2 tag.
// https://learn.microsoft.com/windows/win32/wcs/display-calibration-mhc
type Profile struct {
	Description string
	// What the monitor can do, in nits. Windows silently ignores a profile
	// whose full-screen brightness is above its peak.
	Min, Peak, Full float64
	Primaries       [4][2]float64 // red, green, blue, white
	// Matrix adjusts linear XYZ, and Curves the PQ signal of red, green and
	// blue after it. Both are applied by the graphics card.
	Matrix [3][3]float64
	Curves [3][]float64 // values 0 to 1, evenly spaced; empty for no change
}

// Neutral says whether the profile leaves the picture as it is.
func (p *Profile) Neutral() bool {
	for r := range 3 {
		for c := range 3 {
			if math.Abs(p.Matrix[r][c]-identity[r][c]) > 1e-4 {
				return false
			}
		}
	}
	for _, curve := range p.Curves {
		for i, v := range curve {
			if math.Abs(v-float64(i)/float64(len(curve)-1)) > 1e-3 {
				return false
			}
		}
	}
	return true
}

func s15(v float64) uint32     { return uint32(int32(math.Round(v * 65536))) }
func fromS15(v uint32) float64 { return float64(int32(v)) / 65536 }

var be = binary.BigEndian

func xyzTag(v ...float64) []byte {
	b := append([]byte("XYZ "), 0, 0, 0, 0)
	for _, x := range v {
		b = be.AppendUint32(b, s15(x))
	}
	return b
}

func textTag(s string) []byte {
	u := utf16.Encode([]rune(s))
	b := append([]byte("mluc"), 0, 0, 0, 0)
	for _, v := range []uint32{1, 12, 'e'<<24 | 'n'<<16 | 'U'<<8 | 'S', uint32(2 * len(u)), 28} {
		b = be.AppendUint32(b, v)
	}
	for _, c := range u {
		b = be.AppendUint16(b, c)
	}
	return b
}

func (p *Profile) mhc2() []byte {
	n := len(p.Curves[0])
	curves := p.Curves
	if n == 0 {
		n = 2
		for i := range curves {
			curves[i] = []float64{0, 1}
		}
	}
	const matrixAt, curvesAt = 36, 84
	b := append([]byte("MHC2"), 0, 0, 0, 0)
	b = be.AppendUint32(b, uint32(n))
	b = be.AppendUint32(b, s15(p.Min))
	b = be.AppendUint32(b, s15(p.Peak))
	b = be.AppendUint32(b, matrixAt)
	for i := range 3 {
		b = be.AppendUint32(b, uint32(curvesAt+i*(8+4*n)))
	}
	for _, row := range p.Matrix {
		for _, v := range append(row[:], 0) {
			b = be.AppendUint32(b, s15(v))
		}
	}
	for _, c := range curves {
		b = append(b, 's', 'f', '3', '2', 0, 0, 0, 0)
		for _, v := range c {
			b = be.AppendUint32(b, s15(v))
		}
	}
	return b
}

// Encode writes the profile as an ICC file. It has the same tags as the ones
// Microsoft's Windows HDR Calibration app makes.
func (p *Profile) Encode(now time.Time) ([]byte, error) {
	if !(p.Min >= 0 && p.Min < p.Full && p.Full <= p.Peak && p.Peak <= 10000) {
		return nil, fmt.Errorf("brightness values don't agree: min %.3f, full screen %.1f, peak %.1f", p.Min, p.Full, p.Peak)
	}
	for _, c := range p.Curves {
		if len(c) != len(p.Curves[0]) || len(c) == 1 || len(c) > 4096 {
			return nil, errors.New("the curves must have the same length, 2 to 4096")
		}
		for i, v := range c {
			if !(v >= 0 && v <= 1) || (i > 0 && v < c[i-1]) {
				return nil, errors.New("a curve doesn't rise from 0 to 1")
			}
		}
	}
	chroma := func(c [2]float64) ([]byte, error) {
		if !(c[0] > 0 && c[1] > 0 && c[0]+c[1] < 1) {
			return nil, fmt.Errorf("impossible color coordinates: x %.3f, y %.3f", c[0], c[1])
		}
		// Only the chromaticity is used.
		return xyzTag(c[0]/c[1], 1, (1-c[0]-c[1])/c[1]), nil
	}
	gamma := append([]byte("curv"), 0, 0, 0, 0, 0, 0, 0, 1, 2, 0x33, 0, 0) // 2.2; not used in HDR
	sf := append([]byte("sf32"), 0, 0, 0, 0)
	for r := range 3 {
		for c := range 3 {
			sf = be.AppendUint32(sf, s15(identity[r][c]))
		}
	}
	type tag struct {
		sig  string
		data []byte
	}
	tags := []tag{{"cprt", textTag("No copyright, use freely")}, {"rTRC", gamma}, {"gTRC", gamma}, {"bTRC", gamma}, {"chad", sf}}
	for i, sig := range []string{"rXYZ", "gXYZ", "bXYZ", "wtpt"} {
		d, err := chroma(p.Primaries[i])
		if err != nil {
			return nil, err
		}
		tags = append(tags, tag{sig, d})
	}
	tags = append(tags, tag{"lumi", xyzTag(p.Full, p.Full, p.Full)}, tag{"MHC2", p.mhc2()}, tag{"desc", textTag(p.Description)})

	head := make([]byte, 128)
	be.PutUint32(head[8:], 0x04400000)
	copy(head[12:], "mntrRGB XYZ ")
	now = now.UTC()
	for i, v := range []int{now.Year(), int(now.Month()), now.Day(), now.Hour(), now.Minute(), now.Second()} {
		be.PutUint16(head[24+2*i:], uint16(v))
	}
	copy(head[36:], "acspMSFT")
	for i, v := range []float64{0.9642, 1, 0.8249} { // D50, as ICC asks
		be.PutUint32(head[68+4*i:], s15(v))
	}
	dir := be.AppendUint32(nil, uint32(len(tags)))
	var body []byte
	at := len(head) + 4 + 12*len(tags)
	for i, t := range tags {
		off := at + len(body)
		if t.sig == "gTRC" || t.sig == "bTRC" { // share rTRC's
			off = int(be.Uint32(dir[4+12*1+4:]))
		} else {
			body = append(body, t.data...)
			for len(body)%4 != 0 {
				body = append(body, 0)
			}
		}
		_ = i
		dir = append(dir, t.sig...)
		dir = be.AppendUint32(dir, uint32(off))
		dir = be.AppendUint32(dir, uint32(len(t.data)))
	}
	out := append(append(head, dir...), body...)
	be.PutUint32(out, uint32(len(out)))
	return out, nil
}

// ParseProfile reads what matters in HDR from a profile. One without an MHC2
// tag is an error.
func ParseProfile(b []byte) (*Profile, error) {
	bad := errors.New("not an HDR color profile")
	if len(b) < 132 || string(b[36:40]) != "acsp" {
		return nil, bad
	}
	tags := map[string][]byte{}
	n := int(be.Uint32(b[128:]))
	if n > 200 || len(b) < 132+12*n {
		return nil, bad
	}
	for i := range n {
		e := b[132+12*i:]
		off, size := uint64(be.Uint32(e[4:])), uint64(be.Uint32(e[8:]))
		if off+size > uint64(len(b)) {
			return nil, bad
		}
		tags[string(e[:4])] = b[off : off+size]
	}
	m := tags["MHC2"]
	if len(m) < 36 {
		return nil, bad
	}
	p := &Profile{Min: fromS15(be.Uint32(m[12:])), Peak: fromS15(be.Uint32(m[16:])), Matrix: identity}
	if at := uint64(be.Uint32(m[20:])); at != 0 {
		if at+48 > uint64(len(m)) {
			return nil, bad
		}
		for r := range 3 {
			for c := range 3 {
				p.Matrix[r][c] = fromS15(be.Uint32(m[int(at)+16*r+4*c:]))
			}
		}
	}
	if k := uint64(be.Uint32(m[8:])); k > 1 && k <= 4096 {
		for i := range 3 {
			at := uint64(be.Uint32(m[24+4*i:]))
			if at == 0 {
				continue
			}
			if at+8+4*k > uint64(len(m)) {
				return nil, bad
			}
			p.Curves[i] = make([]float64, k)
			for j := range p.Curves[i] {
				p.Curves[i][j] = fromS15(be.Uint32(m[int(at)+8+4*j:]))
			}
		}
	}
	if l := tags["lumi"]; len(l) >= 20 {
		p.Full = fromS15(be.Uint32(l[12:]))
	}
	for i, sig := range []string{"rXYZ", "gXYZ", "bXYZ", "wtpt"} {
		if t := tags[sig]; len(t) >= 20 {
			x, y, z := fromS15(be.Uint32(t[8:])), fromS15(be.Uint32(t[12:])), fromS15(be.Uint32(t[16:]))
			if s := x + y + z; s > 0 {
				p.Primaries[i] = [2]float64{x / s, y / s}
			}
		}
	}
	return p, nil
}

// profilePrefix starts the name of every profile the app makes. Others are
// never changed or removed.
const profilePrefix = "Easy Calibrate HDR "
