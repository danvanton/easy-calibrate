package follow

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/rand"
	"testing"

	"github.com/danvanton/easy-calibrate/internal/colorsci"
	"github.com/danvanton/easy-calibrate/internal/meter"
	"github.com/danvanton/easy-calibrate/internal/patterns"
)

func quiet(Status) {}

// truth is what the TV shows for a pattern.
func truth(tv *meter.SimTV, p patterns.Patch) colorsci.XYZ {
	tv.ShowColor(p.Signal, p.Color, p.Rel)
	return tv.XYZ()
}

func setUp(f patterns.Format, rng *rand.Rand) *meter.SimTV {
	tv := meter.NewSimTV(f == patterns.HDR10)
	tv.Bright = 50 + 2*rng.Float64()
	tv.Peak *= 0.5 + rng.Float64()
	if f == patterns.SDR {
		tv.Gammas = map[string]float64{"": 1.9 + 0.6*rng.Float64()}
	}
	for i := range tv.GainErr {
		tv.GainErr[i] = 30 * (rng.Float64() - 0.5)
	}
	return tv
}

func TestFollow(t *testing.T) {
	videos := map[string]func(patterns.Format) patterns.Video{
		"check":      func(f patterns.Format) patterns.Video { return patterns.CheckVideo(f, 10, true, 0) },
		"check 5%":   func(f patterns.Format) patterns.Video { return patterns.CheckVideo(f, 5, true, 0) },
		"grays only": func(f patterns.Format) patterns.Video { return patterns.CheckVideo(f, 10, false, 0) },
		"finder":     func(f patterns.Format) patterns.Video { return patterns.FinderVideo(f, 0) },
	}
	for name, video := range videos {
		for _, f := range []patterns.Format{patterns.SDR, patterns.HDR10} {
			for _, speed := range []float64{0.2, 1, 1.5, spyder} {
				t.Run(fmt.Sprint(name, " ", f, " ", speed), func(t *testing.T) {
					t.Parallel()
					missed, patternsSeen, failed := 0, 0, 0
					for seed := int64(0); seed < 12; seed++ {
						rng := rand.New(rand.NewSource(seed))
						tv := setUp(f, rng)
						v := video(f)
						takes := slowMeter(speed, rng)
						src := &Sim{TV: tv, Video: v, Starts: 60*rng.Float64() - 8, Rate: 1.001, Takes: takes}
						res, err := Follow(context.Background(), src, v, quiet)
						if err != nil {
							// A rather slow meter may fail now and then, but it must say so.
							if failed++; speed <= 1 || failed > 1 {
								t.Errorf("%s %s speed %v seed %d: %v", name, f, speed, seed, err)
							}
							continue
						}
						missed += len(res.Missed)
						patternsSeen += len(res.Got) + len(res.Missed)
						for _, g := range res.Got {
							want := truth(tv, g.Patch)
							if math.Abs(g.XYZ.Y-want.Y) > 0.015*want.Y+0.001 {
								t.Errorf("%s %s speed %v seed %d: %s read %.3f, is %.3f", name, f, speed, seed, g.Patch.Name, g.XYZ.Y, want.Y)
							}
						}
					}
					t.Logf("%s %s speed %v: missed %d of %d", name, f, speed, missed, patternsSeen)
					most := patternsSeen / 20
					if speed == spyder {
						most = patternsSeen / 12 // its 21 seconds in the dark only just fit
					}
					if speed <= 1 && missed > most {
						t.Errorf("%s %s speed %v: missed %d of %d", name, f, speed, missed, patternsSeen)
					}
				})
			}
		}
	}
}

// slowMeter is a meter that takes longer in the dark, seconds on light patterns
// times speed. spyder stands for the measured one instead.
func slowMeter(speed float64, rng *rand.Rand) func(float64) float64 {
	if speed == spyder {
		return SpyderLike(rng)
	}
	return func(nits float64) float64 { return speed * (3.5 + 6/(1+nits)) * (0.9 + 0.2*rng.Float64()) }
}

const spyder = -1

// A very slow meter is told so early, and can use the slower video.
func TestFollowSlowMeter(t *testing.T) {
	for _, f := range []patterns.Format{patterns.SDR, patterns.HDR10} {
		missed, all := 0, 0
		defer func() {
			if t.Logf("%s, slow video: missed %d of %d", f, missed, all); missed > all/4 {
				t.Errorf("%s, slow video: too many missed", f)
			}
		}()
		for seed := int64(0); seed < 12; seed++ {
			for _, hold := range []float64{patterns.DefaultHold, patterns.SlowHold} {
				rng := rand.New(rand.NewSource(seed))
				v := patterns.CheckVideo(f, 10, true, hold)
				src := &Sim{TV: setUp(f, rng), Video: v, Starts: 30 * rng.Float64(), Takes: slowMeter(2.6, rng)}
				res, err := Follow(context.Background(), src, v, quiet)
				var slow TooSlow
				if hold == patterns.DefaultHold {
					if !errors.As(err, &slow) || src.now > 200 {
						t.Errorf("%s seed %d: %v after %.0f s", f, seed, err, src.now)
					}
					continue
				}
				if err != nil {
					t.Errorf("%s seed %d, slow video: %v", f, seed, err)
				}
				missed, all = missed+len(res.Missed), all+len(res.Missed)+len(res.Got)
				for _, g := range res.Got {
					if want := truth(src.TV, g.Patch); math.Abs(g.XYZ.Y-want.Y) > 0.015*want.Y+0.001 {
						t.Errorf("%s seed %d, slow video: %s read %.3f, is %.3f", f, seed, g.Patch.Name, g.XYZ.Y, want.Y)
					}
				}
			}
		}
	}
}

// Anything but the whole video from the start gives an error, not readings.
func TestFollowWrongVideo(t *testing.T) {
	v := patterns.CheckVideo(patterns.HDR10, 10, true, 0)
	for name, set := range map[string]func(*Sim){
		"never played":   func(s *Sim) { s.Starts = 1e6 },
		"paused":         func(s *Sim) { s.Stops = s.Starts + 200 },
		"another pace":   func(s *Sim) { s.Video = patterns.CheckVideo(patterns.HDR10, 10, true, patterns.SlowHold) },
		"other patterns": func(s *Sim) { s.Video = patterns.FinderVideo(patterns.HDR10, 0) },
		"more grays":     func(s *Sim) { s.Video = patterns.CheckVideo(patterns.HDR10, 5, true, 0) },
	} {
		for seed := int64(0); seed < 6; seed++ {
			rng := rand.New(rand.NewSource(seed))
			src := &Sim{TV: setUp(patterns.HDR10, rng), Video: v, Starts: 30 * rng.Float64(), Takes: slowMeter(1, rng)}
			set(src)
			res, err := Follow(context.Background(), src, v, quiet)
			if err == nil {
				t.Errorf("%s, seed %d: %d readings", name, seed, len(res.Got))
			}
			if seed == 0 {
				t.Logf("%s: %v after %.0f s", name, err, src.now)
			}
		}
	}
}

// Switched is a TV that plays the wrong video first, and then the right one.
type switched struct {
	*Sim
	right patterns.Video
	at    float64 // when the right one starts, set once the app names the wrong one
}

func (s *switched) Read(ctx context.Context) (colorsci.XYZ, string, error) {
	if s.at > 0 && s.now >= s.at {
		s.Video, s.Starts = s.right, s.at
	}
	return s.Sim.Read(ctx)
}

// The app says which video is playing by mistake, and goes on with the right
// one. It never says so while the right one plays.
func TestFollowNamesOtherVideo(t *testing.T) {
	for _, f := range []patterns.Format{patterns.SDR, patterns.HDR10} {
		check, finder := patterns.CheckVideo(f, 10, true, 0), patterns.FinderVideo(f, 0)
		for _, c := range []struct{ want, played patterns.Video }{{check, finder}, {finder, check}, {check, check}, {finder, finder}} {
			for _, speed := range []float64{1, spyder} {
				t.Run(fmt.Sprint(f, " ", c.want.File[:2], " ", c.played.File[:2], " ", speed), func(t *testing.T) {
					t.Parallel()
					failed := 0
					for seed := int64(0); seed < 12; seed++ {
						rng := rand.New(rand.NewSource(seed))
						src := &switched{Sim: &Sim{TV: setUp(f, rng), Video: c.played, Starts: 30 * rng.Float64(), Takes: slowMeter(speed, rng)}, right: c.want}
						named, when := "", 0.0
						res, err := Follow(context.Background(), src, c.want, func(st Status) {
							if st.Playing != "" && named == "" {
								named, when = st.Playing, src.now
								src.at = src.now + 20
							}
						}, patterns.Videos(f)...)
						if same := c.played.File == c.want.File; same && named != "" || !same && named != c.played.File {
							t.Errorf("seed %d: named %q after %.0f s (%v)", seed, named, when, err)
						}
						if err != nil {
							// A slow meter may fail now and then, as long as it says so.
							if failed++; failed > 1 || speed != spyder {
								t.Errorf("seed %d: %v, named after %.0f s, gave up after %.0f", seed, err, when, src.now)
							}
							continue
						}
						for _, g := range res.Got {
							if want := truth(src.TV, g.Patch); math.Abs(g.XYZ.Y-want.Y) > 0.015*want.Y+0.001 {
								t.Errorf("seed %d: %s read %.3f, is %.3f", seed, g.Patch.Name, g.XYZ.Y, want.Y)
							}
						}
						if seed == 0 {
							t.Logf("named %q after %.0f s", named, when)
						}
					}
				})
			}
		}
	}
}
