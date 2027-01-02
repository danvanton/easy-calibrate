package guide

import (
	"errors"
	"fmt"
	"time"

	"github.com/danvanton/easy-calibrate/internal/follow"
	"github.com/danvanton/easy-calibrate/internal/patterns"
	"github.com/danvanton/easy-calibrate/internal/session"
)

// Steps that are read from one video with all the patterns in it. A sweep can
// also be read from separate files, one per pattern: that is what is left for
// the patterns a video missed, and what the user can choose instead.

// Video is the file to play for such a step.
type Video struct {
	File     string `json:"file"`
	Was      string `json:"was"` // its name on a USB stick from an earlier version
	Patterns int    `json:"patterns"`
	Minutes  int    `json:"minutes"`
}

func sweepVideoOf(s *session.Session) patterns.Video {
	return patterns.CheckVideo(s.Setup.Format, s.Setup.Step, s.Setup.Color, s.Setup.Hold)
}

func videoOf(v patterns.Video) *Video {
	return &Video{File: v.File, Was: v.Was, Patterns: v.Patterns(), Minutes: v.Minutes()}
}

// sweepVideo turns the first step of a sweep into playing the whole video.
func sweepVideo(s *session.Session, step *Step) {
	if !s.Setup.Videos {
		step.MayVideo = true
		return
	}
	step.Video = videoOf(sweepVideoOf(s))
	step.Progress = ""
	step.Message = playVideo(step.Video, "Every pattern is in this one file, and the app reads each while it is up.")
}

// playVideo says what to do with a video, in the order that matters.
func playVideo(v *Video, why string) string {
	return fmt.Sprintf("Press Start here first, then play the video from the beginning and leave it alone for its %d minutes. %s", v.Minutes, why)
}

// VideoFor is the video the current step needs.
func VideoFor(s *session.Session, st Step) (patterns.Video, bool) {
	if st.Video == nil {
		return patterns.Video{}, false
	}
	if isFinder(s.Phase) {
		return finderVideoOf(s), true
	}
	return sweepVideoOf(s), true
}

// UseVideos switches between one video and a file per pattern.
func UseVideos(s *session.Session, on bool) error {
	if s.Setup.Monitor {
		return errors.New("a monitor needs no pattern files")
	}
	s.Setup.Videos = on
	return nil
}

// SlowVideos switches to the videos made for a slow meter.
func SlowVideos(s *session.Session) { s.Setup.Hold = patterns.SlowHold }

// AddVideo stores what was read from the video of the current step.
func AddVideo(s *session.Session, st Step, res follow.Result) error {
	if st.Video == nil {
		return errors.New("the app has already moved on from that step")
	}
	if isFinder(s.Phase) {
		return addFinder(s, res)
	}
	addSweep(s, res)
	return nil
}

// addSweep adds the readings as if they had been taken one by one, in the
// usual order. The steps for patterns that were missed stay open.
func addSweep(s *session.Session, res follow.Result) {
	run := session.VideoRun{Phase: s.Phase, From: s.SweepFrom}
	for _, p := range sweepPlan(s) {
		got := false
		for _, g := range res.Got {
			if g.Patch.Level != p.Level || g.Patch.Color != p.Color {
				continue
			}
			got = true
			Rescore(s, s.AddReading(session.Reading{Phase: s.Phase, Cycle: s.Cycle, Level: p.Level, Color: p.Color,
				XYZ: g.XYZ, Raw: g.Raw, Time: time.Now(), Eval: Evaluate(s, p, g.XYZ)}))
		}
		if !got {
			run.Missed++
		}
	}
	s.Video = &run
}

// manyMissed is how many missed patterns mean that the video is too quick.
const manyMissed = 3

// missedMessage explains why a sweep that was read from a video asks for
// separate files after all.
func missedMessage(s *session.Session) string {
	v := s.Video
	if v == nil || v.Phase != s.Phase || v.From != s.SweepFrom || v.Missed == 0 || s.Redoing != "" {
		return ""
	}
	msg := " The video was past this pattern before your meter could read it, so play it from its own file."
	if v.Missed > 1 {
		msg = fmt.Sprintf(" The video was past %d patterns before your meter could read them, so play those from their own files.", v.Missed)
	}
	if v.Missed >= manyMissed && s.Setup.Hold < patterns.SlowHold {
		msg += " For next time, make the files again for a slow meter, in Setup."
	}
	return msg
}
