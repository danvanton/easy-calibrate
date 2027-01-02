package patterns

import (
	"bytes"
	"context"
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Videos that show one pattern after another, so that a whole check needs one
// file instead of one per pattern. The app works out from its readings when
// the video started (see internal/follow), and reads each pattern while it is
// up.

const (
	// DefaultHold is how long each pattern stays up, in seconds, and SlowHold
	// the same for meters that need longer. Dark grays get nearly twice that,
	// because meters take longest in the dark.
	DefaultHold = 16
	SlowHold    = 30

	videoLead = 10 // seconds of black first, for the player's own text to go away
	videoTail = 4
	darkGray  = 20.0 // percent: grays up to here are up for longer
	replays   = 4    // the first patterns come again at the end, as they may be over before the app has found its place
	// The first Hisense showed these videos at one frame for each that the
	// screen shows, 60 per second, whatever the file said: with 24 per second,
	// patterns were up for 6 seconds instead of 16. At 60 it is right either
	// way. The files with one pattern can have any rate.
	videoRate = 60
	fileRate  = 24
	segment   = 2 // seconds: patterns are made in pieces this long
)

// Slot is one pattern's time in a video, in seconds from its start.
type Slot struct {
	Patch Patch
	Start float64
	End   float64
}

// Video is a file with a series of patterns.
type Video struct {
	File   string
	Was    string // what earlier versions called it
	Title  string
	Format Format
	Slots  []Slot
	Length float64 // seconds
}

// Hold returns a usable time per pattern: even, as patterns are made in
// pieces of two seconds.
func Hold(seconds float64) int {
	if !(seconds > 0) {
		return DefaultHold
	}
	return min(max(int(seconds)/segment*segment, 6), 120)
}

// CheckVideo has every pattern of a check in one file.
func CheckVideo(f Format, step float64, color bool, hold float64) Video {
	grays := Grayscale(f, step)
	n := len(grays) - 1
	plan := append([]Patch{grays[n]}, alternate(grays[:n])...)
	if color {
		plan = append(plan, Colors(f, len(grays)+1)...)
	}
	return newVideo(f, 0, "all patterns", plan, hold)
}

// FinderLevels are the grays of the control finder, in percent.
func FinderLevels() []float64 {
	var out []float64
	for l := 10.0; l <= 95; l += 5 {
		out = append(out, l)
	}
	return out
}

// FinderVideo has finely spaced grays, for finding out which gray each
// control of a multi-point white balance changes.
func FinderVideo(f Format, hold float64) Video {
	var grays []Patch
	for i, l := range FinderLevels() {
		grays = append(grays, NewPatch(f, i+2, l))
	}
	return newVideo(f, 99, "control finder", append([]Patch{NewPatch(f, 1, 100)}, alternate(grays)...), hold)
}

// alternate puts dark and light grays in turn. Each change is then a big one,
// which shows clearly where in the video a reading was taken.
func alternate(grays []Patch) []Patch {
	half := len(grays) / 2
	out := make([]Patch, 0, len(grays))
	for i := half; i < len(grays); i++ {
		if j := i - half; j < half {
			out = append(out, grays[j])
		}
		out = append(out, grays[i])
	}
	return out
}

// newVideo makes a video. Its number comes first, so that the two can't be
// mistaken for each other on a TV that cuts the names off.
func newVideo(f Format, number int, what string, plan []Patch, hold float64) Video {
	h := Hold(hold)
	size := fmt.Sprintf("(%d patterns, %d s each)", len(plan), h)
	name := fmt.Sprintf("%02d %s %s %s", number, strings.ToUpper(what[:1])+what[1:], f.Label(), size)
	v := Video{File: name + ".mp4", Title: name + ", Easy Calibrate", Format: f, Length: videoLead,
		Was: fmt.Sprintf("00 - %s %s %s.mp4", f.Label(), what, size)}
	for _, p := range append(plan[:len(plan):len(plan)], plan[:min(replays, len(plan))]...) {
		d := h
		if p.Color == "" && p.Level <= darkGray {
			d = (h*15/8 + 1) / segment * segment
		}
		v.Slots = append(v.Slots, Slot{Patch: p, Start: v.Length, End: v.Length + float64(d)})
		v.Length += float64(d)
	}
	v.Length += videoTail
	return v
}

// Videos are all the videos that Setup can make for a format.
func Videos(f Format) []Video {
	var out []Video
	for _, hold := range []float64{DefaultHold, SlowHold} {
		for _, step := range []float64{10, 5} {
			out = append(out, CheckVideo(f, step, true, hold), CheckVideo(f, step, false, hold))
		}
		out = append(out, FinderVideo(f, hold))
	}
	return out
}

// Patterns is how many different patterns the video has.
func (v Video) Patterns() int { return len(v.Slots) - min(replays, len(v.Slots)) }

// Minutes is its length, rounded up.
func (v Video) Minutes() int { return int(v.Length+59) / 60 }

// silence is ten seconds without sound (AAC). Players usually go by the sound
// to keep time, and without any, some show pictures as fast as they can.
//
//go:embed silence.m4a
var silence []byte

// encodeVideo joins encoded segments without encoding them again.
func encodeVideo(ctx context.Context, ff, tmp string, o Options, v Video, out string) error {
	var list bytes.Buffer
	add := func(p Patch, seconds float64) error {
		name, err := encodedSegment(ctx, ff, tmp, o, p, videoRate, 1)
		if err != nil {
			return err
		}
		// Pieces of one second. Names relative to the list: no quoting of paths to get wrong.
		list.WriteString(strings.Repeat("file "+name+"\n", int(seconds)))
		return nil
	}
	black := NewPatch(v.Format, 0, 0)
	if err := add(black, videoLead); err != nil {
		return err
	}
	for _, s := range v.Slots {
		if err := add(s.Patch, s.End-s.Start); err != nil {
			return err
		}
	}
	if err := add(black, videoTail); err != nil {
		return err
	}
	lst := filepath.Join(tmp, "video.txt")
	if err := os.WriteFile(lst, list.Bytes(), 0o644); err != nil {
		return err
	}
	quiet := filepath.Join(tmp, "silence.m4a")
	if err := os.WriteFile(quiet, silence, 0o644); err != nil {
		return err
	}
	return run(ctx, ff, append([]string{"-hide_banner", "-loglevel", "error", "-y",
		"-f", "concat", "-i", lst, "-stream_loop", "-1", "-i", quiet,
		"-map", "0:v", "-map", "1:a", "-t", strconv.FormatFloat(v.Length, 'f', -1, 64), "-c", "copy"}, outputArgs(v.Title, out)...)...)
}

// verifyVideo checks that each pattern is up just after the app expects it to
// start. The one before it has ended by then, too.
func verifyVideo(ctx context.Context, ff, path string, o Options, v Video) error {
	for _, s := range v.Slots {
		if err := verifyAt(ctx, ff, path, o, s.Patch, strconv.FormatFloat(s.Start+0.25, 'f', 2, 64)); err != nil {
			return fmt.Errorf("at %.1f s, %s: %w", s.Start, s.Patch.Name, err)
		}
	}
	return nil
}
