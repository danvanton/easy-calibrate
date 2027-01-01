package follow

import (
	"context"
	"math"
	"math/rand"
	"time"

	"github.com/danvanton/easy-calibrate/internal/colorsci"
	"github.com/danvanton/easy-calibrate/internal/meter"
	"github.com/danvanton/easy-calibrate/internal/patterns"
)

// Live reads a real meter in real time.
type Live struct {
	Meter meter.Meter
	began time.Time
}

// NewLive starts the clock.
func NewLive(m meter.Meter) *Live { return &Live{Meter: m, began: time.Now()} }

// Now implements Source.
func (l *Live) Now() float64 { return time.Since(l.began).Seconds() }

// Wait implements Source.
func (l *Live) Wait(ctx context.Context, seconds float64) error {
	return pause(ctx, time.Duration(seconds*float64(time.Second)))
}

// Read implements Source.
func (l *Live) Read(ctx context.Context) (colorsci.XYZ, string, error) {
	r, err := l.Meter.Read(ctx)
	return r.XYZ, r.Raw, err
}

func pause(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Sim plays a video on a simulated TV, and reads it with a meter that takes
// its time. Its clock runs ahead, so that a demo doesn't take minutes.
type Sim struct {
	TV     *meter.SimTV
	Video  patterns.Video
	Starts float64                    // when the user presses play
	Stops  float64                    // when they pause it, 0 for never
	Takes  func(nits float64) float64 // seconds per reading
	Rate   float64                    // seconds of video per second on the TV, 1 if 0
	Delay  time.Duration              // real time per reading
	now    float64
}

// SpyderLike is how long a Spyder5 takes, as measured on an AORUS FV43U with
// ArgyllCMS on 2027-01-01: 4.2 seconds from about 14 nits up, 10 at 2.4 nits,
// 18 at 1 nit, and 21 below that.
func SpyderLike(rng *rand.Rand) func(float64) float64 {
	return func(nits float64) float64 {
		return math.Min(math.Max(2.7+16.3/math.Max(nits, 0.01), 4.2), 21.2) * (0.97 + 0.06*rng.Float64())
	}
}

// Now implements Source.
func (s *Sim) Now() float64 { return s.now }

// Wait implements Source.
func (s *Sim) Wait(ctx context.Context, seconds float64) error {
	s.now += seconds
	return ctx.Err()
}

// Read implements Source. A reading sees everything that was on screen while
// it was taken.
func (s *Sim) Read(ctx context.Context) (colorsci.XYZ, string, error) {
	if err := pause(ctx, s.Delay); err != nil {
		return colorsci.XYZ{}, "", err
	}
	s.show(s.now)
	takes := s.Takes(s.TV.XYZ().Y)
	const parts = 24
	var sum colorsci.XYZ
	for i := 0; i < parts; i++ {
		s.show(s.now + takes*(float64(i)+0.5)/parts)
		c := s.TV.XYZ()
		sum.X, sum.Y, sum.Z = sum.X+c.X/parts, sum.Y+c.Y/parts, sum.Z+c.Z/parts
	}
	s.now += takes
	return sum, "simulated", nil
}

func (s *Sim) show(at float64) {
	rate := s.Rate
	if rate == 0 {
		rate = 1
	}
	if s.Stops > 0 {
		at = math.Min(at, s.Stops)
	}
	at = (at - s.Starts) * rate
	if at < 0 || at > s.Video.Length {
		s.TV.Show(0.35) // the TV's own menu
		return
	}
	for _, sl := range s.Video.Slots {
		if at >= sl.Start && at < sl.End {
			s.TV.ShowColor(sl.Patch.Signal, sl.Patch.Color, sl.Patch.Rel)
			return
		}
	}
	s.TV.Show(0)
}
