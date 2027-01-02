// Package follow reads a video that shows one pattern after another.
//
// The app can't see when the video starts: the user presses play on a remote.
// So it keeps reading the meter, and looks for the one starting time at which
// the readings so far fit the patterns. Once that is clear, it reads each
// pattern while it is up. A reading only counts if it began and ended while
// its pattern was showing, for every starting time that still fits. Patterns
// that got no such reading are left for the user to play on their own, so a
// slow meter costs time but never gives a wrong reading.
package follow

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/danvanton/easy-calibrate/internal/colorsci"
	"github.com/danvanton/easy-calibrate/internal/patterns"
)

// Source is a meter and a clock.
type Source interface {
	Now() float64 // seconds since following began
	Wait(ctx context.Context, seconds float64) error
	Read(ctx context.Context) (colorsci.XYZ, string, error) // the color, and the meter's own output
}

// Got is the reading of one pattern.
type Got struct {
	Patch   patterns.Patch
	XYZ     colorsci.XYZ
	Raw     string
	Seconds float64 // how long the meter took
}

// Status is how far it has got.
type Status struct {
	Found   bool    `json:"found"`   // the video is playing and the app knows where it is
	Pattern string  `json:"pattern"` // the one that is up
	Done    int     `json:"done"`    // patterns that have come up so far
	Total   int     `json:"total"`
	Left    float64 `json:"left"` // seconds until the end
	// Playing is the file the TV seems to play instead, while not Found.
	Playing string `json:"playing,omitempty"`
}

// Result is what came out of a video.
type Result struct {
	Got     []Got            // in the order of the video
	Missed  []patterns.Patch // no reading fitted in their time
	Slowest float64          // seconds, the longest reading
}

const (
	settle    = 1.0   // seconds after a pattern comes up before a reading counts
	endGuard  = 0.25  // seconds before its end
	slack     = 0.75  // seconds a change may seem to come early or late, as TVs play a little fast or slow
	step      = 0.25  // seconds between the starting times that are tried
	rough     = 0.5   // the same while the app has no idea yet
	often     = 4.0   // seconds between those searches, which are long
	giveUp    = 90.0  // seconds to find the place again after losing it
	nearby    = 4.0   // seconds around a known starting time to look again
	enough    = 3     // readings of one pattern
	early     = 30.0  // seconds the video may have been playing already
	patience  = 180.0 // seconds to start the video in, on top of what finding it takes
	minSlots  = 5     // patterns that have to fit before the app believes a starting time
	minShare  = 0.5   // share of the patterns that has to fit at the end
	maxWrong  = 0.15  // share of the readings that may not fit
	unclear   = 10.0  // seconds the starting times that fit may lie apart
	mismatch  = 2.0   // what a reading that doesn't fit costs; one that fits earns 1
	rival     = 0.7   // another starting time that scores this share of the best makes it unclear
	maxFailed = 4     // failed readings in a row
	lostAfter = 3     // readings in a row that don't fit
)

var (
	errNotFound = errors.New("the readings didn't match the video. Check its name, press Start first, then play it from the beginning without pausing")
	errLost     = errors.New("the video seems to have stopped or jumped. Start again, and play it from the beginning without pausing")
)

// TooSlow says that the meter needs too long per reading for a video.
type TooSlow struct{ Seconds, Hold float64 }

func (e TooSlow) Error() string {
	return fmt.Sprintf("the meter takes about %.0f seconds per reading, and the patterns in this video change after %.0f", e.Seconds, e.Hold)
}

// WrongSpeed says that the TV plays the video faster or slower than it should.
type WrongSpeed struct{ Rate float64 }

func (e WrongSpeed) Error() string {
	if e.Rate < 1 {
		return "the TV plays this video much too slowly"
	}
	return "the TV plays this video much too fast, so its patterns are over too soon to read"
}

// rates are the speeds a video may be played at by mistake: one frame for
// each that the screen shows, whatever the file says. The first Hisense played
// a video with 24 frames per second at 60.
var rates = []float64{2.5, 2, 0.5, 0.4}

// wrongSpeed finds the speed at which the readings fit, if they fit much
// better than at the right one; otherwise 0.
func wrongSpeed(v patterns.Video, samples []sample, most float64) float64 {
	if len(samples) < minSlots+2 {
		return 0
	}
	found := 0.0
	for _, r := range rates {
		// In the video's own time, which also makes allowances shorter when it
		// runs fast. It may have been playing for a while there, too.
		own := slices.Clone(samples)
		ahead := math.Max(0, 1.5*early*r-early)
		for i := range own {
			own[i].start, own[i].end = own[i].start*r+ahead, own[i].end*r+ahead
		}
		if f := locateAt(v, own, fit{}, r); f.ok && f.slots > minSlots && f.score > most {
			most, found = f.score, r
		}
	}
	return found
}

// atLeast is the score that anything else than the video playing as it should
// has to beat.
func atLeast(v patterns.Video, samples []sample) float64 {
	most := 0.0
	for at := -early; at <= samples[len(samples)-1].end; at += rough {
		most = math.Max(most, 2*score(v, samples, at).score)
	}
	return most
}

// tooSlow checks that two readings of a pattern would fit in its time. With
// less than that, most readings are across a change, and the app can't tell
// well enough when the video started. Dark patterns stay up longer, so only
// the lighter readings count.
func tooSlow(v patterns.Video, samples []sample) error {
	least, most := math.Inf(1), 0.0
	for _, s := range samples {
		least, most = math.Min(least, s.xyz.Y), math.Max(most, s.xyz.Y)
	}
	if most <= 20*least {
		return nil // the TV's menu, probably
	}
	var took []float64
	white := slices.IndexFunc(samples, func(s sample) bool { return s.xyz.Y > 0.5*most })
	for _, s := range samples[white:] {
		if s.xyz.Y > 0.1*most {
			took = append(took, s.end-s.start)
		}
	}
	hold := v.Slots[0].End - v.Slots[0].Start
	if len(took) < minSlots {
		return nil
	}
	// The quickest: a reading that began in the dark is slow with any meter.
	if quickest := slices.Min(took); quickest > hold/2 {
		return TooSlow{quickest, hold}
	}
	return nil
}

// sample is one reading with when it began and ended.
type sample struct {
	start, end float64
	xyz        colorsci.XYZ
	raw        string
}

// Follow reads the patterns of a video. It returns when the video has ended.
// others are files that may be played by mistake.
func Follow(ctx context.Context, src Source, v patterns.Video, report func(Status), others ...patterns.Video) (Result, error) {
	var samples []sample
	var f fit
	slowest := map[bool]float64{} // by whether the pattern is dark
	failed, lost := 0, 0
	searched, lostAt := math.Inf(-1), 0.0
	started := 0.0 // when the user was last told what to play
	suspect := ""  // the other file that the newest search found
	speed := 0.0   // and the wrong speed it found
	var other *mixUp
	last := v.Slots[len(v.Slots)-1].End
	total := v.Patterns()
	report(Status{Total: total})
	for {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		now := src.Now()
		if f.ok {
			if now >= f.hi+last {
				break
			}
			st := Status{Found: true, Total: total, Left: math.Max(0, f.mid()+v.Length-now)}
			wait := 0.0
			for i, s := range v.Slots {
				if now >= f.lo+s.End {
					continue
				}
				st.Done, st.Pattern = min(i+1, total), s.Patch.Name
				from := f.hi + s.Start + settle
				if now < from {
					wait = from - now
				} else if i+1 < len(v.Slots) && (f.readings(v, samples, s) >= enough || now+slowest[dark(s.Patch)] > f.lo+s.End-endGuard) {
					// Another reading isn't needed, or wouldn't fit. Be ready for the next pattern.
					wait = f.hi + v.Slots[i+1].Start + settle - now
				}
				break
			}
			report(st)
			if wait > 0.01 {
				if err := src.Wait(ctx, math.Min(wait, 1)); err != nil {
					return Result{}, err
				}
				continue
			}
		} else if lostAt == 0 && now > started+patience+v.Slots[min(2*minSlots, len(v.Slots)-1)].Start {
			return Result{}, errNotFound
		}
		start := src.Now()
		xyz, raw, err := src.Read(ctx)
		end := src.Now()
		if ctx.Err() != nil {
			return Result{}, ctx.Err()
		}
		if err != nil {
			if failed++; failed >= maxFailed {
				return Result{}, fmt.Errorf("the meter failed %d times in a row: %w", failed, err)
			}
			if err := src.Wait(ctx, 0.5); err != nil {
				return Result{}, err
			}
			continue
		}
		failed = 0
		if other != nil {
			// Readings of the wrong video would only confuse.
			started = end
			if !other.stopped(sample{start, end, xyz, raw}) {
				continue
			}
			samples, other, suspect = other.newest, nil, ""
			report(Status{Total: total})
		} else {
			samples = append(samples, sample{start, end, xyz, raw})
		}
		if err := tooSlow(v, samples); err != nil {
			return Result{}, err
		}
		if f.ok {
			if g := locate(v, samples, f); g.ok {
				f, lost = g, 0
			} else if lost++; lost >= lostAfter {
				// It was wrong about the start, or the video stopped.
				f, lostAt = fit{}, end
			}
		} else if end-searched >= often {
			searched = end
			most := 0.0
			if f = locate(v, samples, f); !f.ok {
				most = atLeast(v, samples)
			}
			if f.ok {
				if g := locate(v, samples, f); g.ok {
					f = g
				}
				suspect = ""
			} else if o := mixedUp(v, others, samples, most); o == nil || o.v.File != suspect {
				suspect = "" // one search can be wrong, so it takes two
				if o != nil {
					suspect = o.v.File
				}
			} else {
				other, lostAt = o, 0
				report(Status{Total: total, Playing: o.v.File})
			}
			if was := speed; !f.ok && other == nil {
				if speed = wrongSpeed(v, samples, most); speed > 0 && speed == was {
					return Result{}, WrongSpeed{speed}
				}
			}
			if !f.ok && lostAt > 0 && end-lostAt > giveUp {
				return Result{}, errLost
			}
		}
		if f.ok {
			if s, in := f.slotOf(v, samples[len(samples)-1]); in {
				d := dark(s.Patch)
				slowest[d] = math.Max(slowest[d], end-start)
			}
		}
	}
	res := collect(v, samples, f)
	if len(res.Got) == 0 || f.slots < int(math.Ceil(minShare*float64(total))) {
		return Result{}, errNotFound
	}
	return res, nil
}

// mixUp is another video that the TV is playing.
type mixUp struct {
	v      patterns.Video
	f      fit
	white  float64
	newest []sample // the last few readings
}

// mixedUp finds the one among others that the TV seems to be playing. The
// right one shares many patterns with them, so another has to fit much better,
// and with more patterns than usual.
func mixedUp(v patterns.Video, others []patterns.Video, samples []sample, most float64) *mixUp {
	if len(samples) < minSlots+2 {
		return nil
	}
	var found *mixUp
	for _, o := range others {
		if o.File == v.File {
			continue
		}
		if f := locate(o, samples, fit{}); f.ok && f.slots >= minSlots+2 && f.score > most {
			most = f.score
			found = &mixUp{v: o, f: f, white: whiteAt(o, samples, f.mid())}
		}
	}
	return found
}

// stopped takes a new reading, and says whether the other video has ended or
// the user has stopped it.
func (m *mixUp) stopped(s sample) bool {
	m.newest = append(m.newest[max(0, len(m.newest)-lostAfter):], s)
	if s.end > m.f.hi+m.v.Slots[len(m.v.Slots)-1].End {
		return true
	}
	wrong := 0
	for _, s := range m.newest {
		if sl, ok := m.f.slotOf(m.v, s); ok && !looksLike(m.v.Format, sl.Patch, s.xyz, m.white) {
			wrong++
		}
	}
	return wrong >= 2
}

func dark(p patterns.Patch) bool { return p.Color == "" && p.Level <= 20 }

// fit is the range of starting times that the readings fit.
type fit struct {
	lo, hi float64
	slots  int // different patterns that fitted
	score  float64
	ok     bool
}

func (f fit) mid() float64 { return (f.lo + f.hi) / 2 }

// slotOf is the pattern that was up for all of a reading, whichever of the
// starting times is right.
func (f fit) slotOf(v patterns.Video, s sample) (patterns.Slot, bool) {
	for _, sl := range v.Slots {
		if s.start >= f.hi+sl.Start+settle && s.end <= f.lo+sl.End-endGuard {
			return sl, true
		}
	}
	return patterns.Slot{}, false
}

// readings is how many of the newest readings are of a pattern for certain.
func (f fit) readings(v patterns.Video, samples []sample, sl patterns.Slot) int {
	n := 0
	for i := len(samples) - 1; i >= 0; i-- {
		if got, ok := f.slotOf(v, samples[i]); !ok || got.Start != sl.Start {
			break
		}
		n++
	}
	return n
}

// try scores one starting time.
type try struct {
	at, score    float64
	right, wrong int
	slots        int
}

// locate finds when the video started. Once that is known, it only looks
// around the starting times that fitted before.
func locate(v patterns.Video, samples []sample, was fit) fit {
	return locateAt(v, samples, was, 1)
}

// locateAt is the same for samples in the time of a video at another speed.
func locateAt(v patterns.Video, samples []sample, was fit, rate float64) fit {
	if len(samples) < minSlots {
		return fit{}
	}
	var tries []try
	best := 0
	from, to, by := -early, samples[len(samples)-1].end, rough*max(1, rate)
	if was.ok {
		from, to, by = was.lo-nearby, was.hi+nearby, step
	}
	for at := from; at <= to; at += by {
		tries = append(tries, score(v, samples, at))
		if n := len(tries) - 1; tries[n].score > tries[best].score {
			best = n
		}
	}
	b := tries[best]
	if b.slots < minSlots || float64(b.wrong) > maxWrong*float64(b.right+b.wrong) {
		return fit{}
	}
	// Every time that fits about as well may be the right one. They can have
	// others between them that don't fit, so take the whole span.
	f := fit{lo: b.at, hi: b.at, slots: b.slots, score: b.score, ok: true}
	for _, t := range tries {
		if t.wrong <= b.wrong && t.score >= rival*b.score {
			f.lo, f.hi = math.Min(f.lo, t.at), math.Max(f.hi, t.at)
		}
	}
	if f.hi-f.lo > unclear {
		return fit{}
	}
	return f
}

func score(v patterns.Video, samples []sample, at float64) try {
	t := try{at: at}
	white := whiteAt(v, samples, at)
	seen := map[string]bool{}
	i := 0
	for _, s := range samples {
		for i < len(v.Slots) && v.Slots[i].End+at-slack < s.end {
			i++
		}
		if i == len(v.Slots) {
			break
		}
		if s.start < v.Slots[i].Start+at+slack {
			continue // across a change, or before the video
		}
		if p := v.Slots[i].Patch; looksLike(v.Format, p, s.xyz, white) {
			t.right++
			seen[p.Name+p.Color] = true
		} else {
			t.wrong++
		}
	}
	t.slots = len(seen)
	t.score = float64(t.right) - mismatch*float64(t.wrong)
	return t
}

// whiteAt is the light of the white pattern for a starting time: the brightest
// reading in its time, or the brightest of all if it got none.
func whiteAt(v patterns.Video, samples []sample, at float64) float64 {
	in, all := 0.0, 0.0
	for _, s := range samples {
		if s.start >= at {
			all = math.Max(all, s.xyz.Y)
		}
		if s.start >= at+v.Slots[0].Start && s.end <= at+v.Slots[0].End {
			in = math.Max(in, s.xyz.Y)
		}
	}
	if in > 0 {
		return in
	}
	return all
}

// looksLike says whether a reading could be of a pattern, on a TV that hasn't
// been calibrated yet. It is for telling patterns apart, not for judging them.
func looksLike(f patterns.Format, p patterns.Patch, c colorsci.XYZ, white float64) bool {
	if !(white > 0) {
		return false
	}
	want := white * math.Pow(p.Signal, 2.3)
	if f == patterns.HDR10 {
		want = math.Min(colorsci.PQToNits(p.Signal), white)
	}
	if p.Level == 0 {
		return c.Y < math.Min(0.01*white, 1)
	}
	if !(c.Y > 0) {
		return false
	}
	x, y := c.Chromaticity()
	wx, wy := colorsci.D65(1).Chromaticity()
	dx, dy := x-wx, y-wy
	if p.Color != "" && p.Color != patterns.ColorWhite {
		tx, ty := p.Rel.Chromaticity()
		tx, ty = tx-wx, ty-wy
		size, full := math.Hypot(dx, dy), math.Hypot(tx, ty)
		return size > 0.35*full && dx*tx+dy*ty > 0.9*size*full && near(c.Y, want*p.Rel.Y, 1.1)
	}
	if p.Signal >= 0.3 && math.Hypot(dx, dy) > 0.075 {
		return false
	}
	// Near black, a Brightness that is too high can multiply the light, and
	// one that is too low can take it all away.
	most, least := want*2.35, want/2.35
	if p.Signal < 0.3 {
		least -= 0.015 * white
		if f == patterns.HDR10 {
			most += 0.006 * white
		} else {
			most = math.Max(most, 0.125*white)
		}
	}
	return c.Y < most && c.Y > least
}

// near compares two light levels on a logarithmic scale.
func near(a, b, within float64) bool { return math.Abs(math.Log(a/b)) < within }

// collect takes the readings that belong to one pattern for certain. Patterns
// that come twice count the first time, and the second only if that was missed.
func collect(v patterns.Video, samples []sample, f fit) Result {
	var res Result
	white := whiteAt(v, samples, f.mid())
	bySlot := make([][]sample, len(v.Slots))
	for _, s := range samples {
		sl, ok := f.slotOf(v, s)
		if !ok {
			continue
		}
		res.Slowest = math.Max(res.Slowest, s.end-s.start)
		if looksLike(v.Format, sl.Patch, s.xyz, white) {
			i := slices.IndexFunc(v.Slots, func(x patterns.Slot) bool { return x.Start == sl.Start })
			bySlot[i] = append(bySlot[i], s)
		}
	}
	n := v.Patterns()
	for i := 0; i < n; i++ {
		ss := bySlot[i]
		if i+n < len(v.Slots) && len(ss) == 0 {
			ss = bySlot[i+n]
		}
		if len(ss) == 0 {
			res.Missed = append(res.Missed, v.Slots[i].Patch)
			continue
		}
		g := Got{Patch: v.Slots[i].Patch, Raw: ss[len(ss)-1].raw}
		for _, s := range ss {
			k := 1 / float64(len(ss))
			g.XYZ.X += s.xyz.X * k
			g.XYZ.Y += s.xyz.Y * k
			g.XYZ.Z += s.xyz.Z * k
			g.Seconds = math.Max(g.Seconds, s.end-s.start)
		}
		res.Got = append(res.Got, g)
	}
	return res
}
