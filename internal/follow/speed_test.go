package follow

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"testing"

	"github.com/danvanton/easy-calibrate/internal/colorsci"
	"github.com/danvanton/easy-calibrate/internal/patterns"
)

// played gives back readings that were taken earlier.
type played struct {
	samples []sample
	now     float64
}

func (p *played) Now() float64 { return p.now }
func (p *played) Wait(ctx context.Context, seconds float64) error {
	p.now += seconds
	return ctx.Err()
}
func (p *played) Read(ctx context.Context) (colorsci.XYZ, string, error) {
	if len(p.samples) == 0 {
		return colorsci.XYZ{}, "", errors.New("no more readings")
	}
	s := p.samples[0]
	p.samples, p.now = p.samples[1:], s.end
	return s.xyz, "", nil
}

// The readings that the first Hisense gave on 2027-01-01: the right video, in
// SDR, at 60 frames per second instead of 24. The app looked for it for six
// and a half minutes and couldn't say what was wrong.
func TestFollowRealFastVideo(t *testing.T) {
	f, err := os.Open("testdata/hisense-sdr.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	src := &played{}
	for sc := bufio.NewScanner(f); sc.Scan(); {
		var s sample
		if _, err := fmt.Sscan(sc.Text(), &s.start, &s.end, &s.xyz.X, &s.xyz.Y, &s.xyz.Z); err != nil {
			t.Fatal(err)
		}
		src.samples = append(src.samples, s)
	}
	_, err = Follow(context.Background(), src, patterns.CheckVideo(patterns.SDR, 10, true, 0), quiet, patterns.Videos(patterns.SDR)...)
	var speed WrongSpeed
	if !errors.As(err, &speed) || speed.Rate < 2 || src.now > 120 {
		t.Errorf("%v after %.0f s", err, src.now)
	}
	t.Logf("%v, after %.0f s", err, src.now)
}

// Other TVs may do the same. Whatever the meter, it is never read wrongly, and
// mostly named.
func TestFollowFastVideo(t *testing.T) {
	for _, f := range []patterns.Format{patterns.SDR, patterns.HDR10} {
		v := patterns.CheckVideo(f, 10, true, 0)
		for _, rate := range []float64{2.5, 2, 0.4} {
			for _, speed := range []float64{1, spyder} {
				t.Run(fmt.Sprint(f, " ", rate, " ", speed), func(t *testing.T) {
					t.Parallel()
					named, n := 0, 8
					for seed := range n {
						rng := rand.New(rand.NewSource(int64(seed)))
						src := &Sim{TV: setUp(f, rng), Video: v, Starts: 20 * rng.Float64(), Takes: slowMeter(speed, rng), Rate: rate}
						res, err := Follow(context.Background(), src, v, quiet, patterns.Videos(f)...)
						var wrong WrongSpeed
						if errors.As(err, &wrong) {
							if named++; (wrong.Rate > 1) != (rate > 1) {
								t.Errorf("seed %d: %v", seed, err)
							}
						} else if err == nil {
							t.Errorf("seed %d: took %d readings", seed, len(res.Got))
						}
					}
					t.Logf("named %d of %d", named, n)
					if named < n/2 {
						t.Errorf("named only %d of %d", named, n)
					}
				})
			}
		}
	}
}
