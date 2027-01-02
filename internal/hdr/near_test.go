package hdr

import (
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/danvanton/easy-calibrate/internal/colorsci"
)

// saved reads a real calibration, before and after correcting.
func saved(t *testing.T, name string) (before, after []Reading) {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	now := &before
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		l = strings.TrimSpace(l) // Git may check it out with \r\n
		if l == "# after" {
			now = &after
		}
		if l[0] == '#' {
			continue
		}
		f := strings.Split(l, "|")
		r := Reading{Patch: Patch{Kind: f[0], Name: strings.ReplaceAll(f[1], "_", " "), Repeat: f[2] == "1"}}
		if r.Patch.Kind == Gray {
			r.Patch.Level, _ = strconv.ParseFloat(strings.TrimSuffix(r.Patch.Name, "% gray"), 64)
		} else if r.Patch.Kind == Full || r.Patch.Kind == Top {
			r.Patch.Level = 100
		}
		if _, err := fmt.Sscan(f[3]+" "+f[4], &r.Patch.RGB[0], &r.Patch.RGB[1], &r.Patch.RGB[2], &r.XYZ.X, &r.XYZ.Y, &r.XYZ.Z); err != nil {
			t.Fatal(err)
		}
		*now = append(*now, r)
	}
	return before, after
}

// fv43u acts like the monitor did in the saved calibrations. From the grays
// and the mixes that were read, the light behind the panel gets a quarter
// brighter once a mix is about as bright as the 76 % gray, and a mix of three
// different signals is a bit darker than the grays promise.
type fv43u struct {
	panel  mat
	curves [3]response // without that
	need   vec
}

func behind(s vec) float64 {
	at := maxCode * (0.263*s[0] + 0.678*s[1] + 0.059*s[2])
	apart := maxCode * (math.Max(s[0], math.Max(s[1], s[2])) - math.Min(s[0], math.Min(s[1], s[2])))
	ramp := func(v, from, to float64) float64 { return math.Min(math.Max((v-from)/(to-from), 0), 1) }
	return (1 + 0.26*ramp(at, 769, 776)) * (1 - 0.08*ramp(apart, 12, 25))
}

func newFV43U(t *testing.T, rs []Reading) fv43u {
	t.Helper()
	panel, curves, err := model(rs, true)
	if err != nil {
		t.Fatal(err)
	}
	for c := range curves {
		for i, p := range curves[c] {
			curves[c][i].ratio /= behind(vec{p.v, p.v, p.v})
		}
	}
	return fv43u{panel, curves, panel.inverse().apply(to2020.apply(vec{1, 1, 1}))}
}

func (m fv43u) XYZ(signals vec) colorsci.XYZ {
	var l vec
	for c := range l {
		l[c] = m.curves[c].light(signals[c]) * behind(signals)
	}
	return toXYZ(m.panel.apply(l))
}

// The grays just below the brightest white, which came out too dark and red.
func TestNearWhites(t *testing.T) {
	for _, name := range []string{"fv43u-hdr-1.txt", "fv43u-hdr-2.txt"} {
		t.Run(name, func(t *testing.T) {
			rs, after := saved(t, name)
			monitor := newFV43U(t, rs)
			panel := monitor.panel
			white := func(c *Correction, level float64) (got, want vec) {
				nits := math.Min(colorsci.PQToNits(level/100), c.Peak)
				return shares(panel, monitor.XYZ(c.sends(vec{nits, nits, nits}))), vec{nits, nits, nits}
			}
			off := func(got, want vec) float64 {
				d := 0.0
				for c := range got {
					d = math.Max(d, math.Abs(got[c]/want[c]-1))
				}
				return d
			}
			opt := Options{Curve: true, Colors: true}
			old, err := Solve(rs, opt)
			if err != nil {
				t.Fatal(err)
			}
			// The pretend monitor does what the real one did with that correction.
			for _, level := range []float64{60, 65, 70, 75} {
				got, _ := white(old, level)
				real, _ := meanOf(after, Gray, level)
				t.Logf("%.0f%%: real %.0f, pretend %.0f", level, shares(panel, real), got)
				if d := off(got, shares(panel, real)); d > 0.08 {
					t.Errorf("%.0f%%: %.0f %% away from the real one", level, 100*d)
				}
			}
			n := 0
			for ps := more(rs); len(ps) > 0; ps = more(rs) {
				for _, p := range ps {
					if n++; p.Kind != Near || n > nearSteps*nearTries {
						t.Fatalf("patch %d: %+v", n, p)
					}
					var s vec
					for c := range s {
						s[c] = float64(p.RGB[c]) / maxCode
					}
					rs = append(rs, Reading{Patch: p, XYZ: monitor.XYZ(s)})
					t.Logf("%s %v: %.0f", p.Name, p.RGB, shares(panel, rs[len(rs)-1].XYZ))
				}
			}
			c, err := Solve(rs, opt)
			if err != nil {
				t.Fatal(err)
			}
			if c.Peak != old.Peak {
				t.Errorf("peak %.0f, was %.0f", c.Peak, old.Peak)
			}
			worstWas, worst := 0.0, 0.0
			for level := 60.0; level <= 76; level++ {
				was, want := white(old, level)
				got, _ := white(c, level)
				worstWas, worst = math.Max(worstWas, off(was, want)), math.Max(worst, off(got, want))
				t.Logf("%.0f%%: want %.0f, was %.0f (%.0f %%), now %.0f (%.0f %%)", level, want[0], was, 100*off(was, want), got, 100*off(got, want))
			}
			if worst > 0.8*worstWas {
				t.Errorf("one of the grays is %.0f %% off, was %.0f %%", 100*worst, 100*worstWas)
			}
			got, want := white(c, 70)
			if light := toXYZ(to2020.apply(got)).Y / want[0]; off(got, want) > 0.06 || math.Abs(light-1) > 0.035 {
				t.Errorf("70%%: %.0f, want %.0f, light %.3f", got, want, light)
			}
		})
	}
}

// Test build 8 on the same monitor. Its light jumped from 529 to 676 nits
// between two nearly equal mixes, so the white at 584 nits it looked for isn't
// there. What it made of those tries had more green and blue than the
// brightest white, and as curves can't go down again, every white above it
// came out with 6 % too little red.
func TestNearWhitesAcrossAJump(t *testing.T) {
	rs, after := saved(t, "fv43u-hdr-3.txt")
	panel, _, err := model(rs, true)
	if err != nil {
		t.Fatal(err)
	}
	signal, top, ok := brightestWhite(rs, panel)
	if !ok {
		t.Fatal("no brightest white")
	}
	for i, r := range rs {
		for j, n := range []string{"White at 508 nits", "White at 584 nits"} {
			if strings.HasPrefix(r.Patch.Name, n) {
				rs[i].Patch.Level = levelOf(nearNits(top)[j])
			}
		}
	}
	real, _ := meanOf(after, Gray, 100)
	if s := shares(panel, real); s[0] > 0.96*s[1] {
		t.Fatalf("that run's white was fine: %.0f", s)
	}
	mixes := nearWhites(rs, panel)
	if len(mixes) != nearSteps {
		t.Fatalf("%d mixes", len(mixes))
	}
	for c, v := range mixes[1].signal { // between the two tries
		if v *= maxCode; v < []float64{791, 760, 755}[c]-1 || v > []float64{793, 762, 759}[c]+1 {
			t.Errorf("channel %d: %.1f", c, v)
		}
	}
	c, err := Solve(rs, Options{Curve: true, Colors: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, nits := range []float64{600, 650, 700, 10000} {
		got := c.sends(vec{nits, nits, nits})
		for i := range got {
			if got[i] > signal[i]+0.001 || nits >= 700 && got[i] < signal[i]-0.001 {
				t.Errorf("%.0f nits, channel %d: signal %.1f, the brightest white has %.1f", nits, i, got[i]*maxCode, signal[i]*maxCode)
			}
		}
	}
}

// A laptop's OLED screen whose grays were all about 40 % too dark, with normal
// colors. Test build 10 took that for a meter that had slipped off.
func TestDarkScreen(t *testing.T) {
	rs, _ := saved(t, "zenbook-hdr.txt")
	panel, curves, err := model(rs, true)
	if err != nil {
		t.Fatal(err)
	}
	read := func(s vec) colorsci.XYZ { // the channels of an OLED just add up
		var l vec
		for c := range l {
			l[c] = curves[c].light(s[c])
		}
		return toXYZ(panel.apply(l))
	}
	for n, ps := 0, more(rs); len(ps) > 0; ps = more(rs) {
		for _, p := range ps {
			if n++; n > topTries+nearSteps*nearTries {
				t.Fatal("it keeps reading")
			}
			rs = append(rs, Reading{Patch: p, XYZ: read(vec{float64(p.RGB[0]) / maxCode, float64(p.RGB[1]) / maxCode, float64(p.RGB[2]) / maxCode})})
		}
	}
	c, err := Solve(rs, Options{Curve: true, Colors: true})
	if err != nil {
		t.Fatal(err)
	}
	if c.Peak < 440 || c.Limited {
		t.Errorf("peak %.0f, limited %v", c.Peak, c.Limited)
	}
	for _, level := range []float64{20, 30, 40, 50, 60, 65, 70, 100} {
		nits := math.Min(colorsci.PQToNits(level/100), c.Peak)
		for i, got := range shares(panel, read(c.sends(vec{nits, nits, nits}))) {
			if math.Abs(got/nits-1) > 0.03 {
				t.Errorf("%.0f%%, channel %d: %.1f nits, want %.1f", level, i, got, nits)
			}
		}
	}
}
