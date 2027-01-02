package server

import (
	"context"
	"errors"
	"log"
	"math/rand"
	"net/http"
	"path/filepath"
	"time"

	"github.com/danvanton/easy-calibrate/internal/follow"
	"github.com/danvanton/easy-calibrate/internal/guide"
	"github.com/danvanton/easy-calibrate/internal/patterns"
	"github.com/danvanton/easy-calibrate/internal/session"
)

// videoRun is the app reading a video with many patterns. It goes on by
// itself: the page only shows how far it is, and can be closed meanwhile.
type videoRun struct {
	Running bool   `json:"running"`
	File    string `json:"file"`
	follow.Status
	// Readings taken so far, and the newest, to show that the meter works.
	Readings int     `json:"readings"`
	Nits     float64 `json:"nits"`
	Error    string  `json:"error,omitempty"`
	BadSpeed bool    `json:"badSpeed,omitempty"` // the TV plays the video at another speed
	TooSlow  bool    `json:"tooSlow,omitempty"`  // the meter needs the slower video
	cancel   context.CancelFunc
}

const (
	demoStart  = 6.0 // seconds until the demo's user has pressed play
	demoFaster = 8   // the demo's readings are this much quicker in a video, as there are so many
)

var errVideoRunning = errors.New("the app is reading the video. Press Stop first")

// videoRunning reports whether a video is being read. Call with s.mu held.
func (s *Server) videoRunning() bool { return s.video != nil && s.video.Running }

// stopVideoLocked gives up on the video being read, if any.
func (s *Server) stopVideoLocked() {
	if s.video != nil && s.video.cancel != nil {
		s.video.cancel()
	}
	s.video = nil
}

// handleVideo starts or stops reading the video of the current step, or
// switches between one video and a file per pattern.
func (s *Server) handleVideo(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sess == nil {
		fail(w, http.StatusConflict, errors.New("no session"))
		return
	}
	action := r.PathValue("action")
	if s.videoRunning() && action != "stop" {
		fail(w, http.StatusConflict, errVideoRunning)
		return
	}
	switch action {
	case "start":
		if err := s.startVideoLocked(); err != nil {
			fail(w, http.StatusConflict, err)
			return
		}
	case "stop":
		s.stopVideoLocked()
	case "use", "files":
		if err := guide.UseVideos(s.sess, action == "use"); err != nil {
			fail(w, http.StatusConflict, err)
			return
		}
		s.stopVideoLocked()
		s.advanceLocked()
	case "slow": // the stick has the files for a slow meter
		guide.SlowVideos(s.sess)
		s.stopVideoLocked()
		s.advanceLocked()
	default:
		http.NotFound(w, r)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) startVideoLocked() error {
	if err := s.ensureMeterLocked(); err != nil {
		return err
	}
	st := guide.Next(s.sess)
	v, ok := guide.VideoFor(s.sess, st)
	if !ok {
		return errors.New("this step has no video")
	}
	if !s.readMu.TryLock() {
		return errors.New("the meter is busy with another reading")
	}
	var src follow.Source = follow.NewLive(s.m)
	if s.simTV != nil {
		src = &follow.Sim{TV: s.simTV, Video: v, Starts: demoStart, Delay: s.cfg.SimDelay / demoFaster,
			Takes: follow.SpyderLike(rand.New(rand.NewSource(time.Now().UnixNano())))}
	}
	ctx, cancel := context.WithCancel(context.Background())
	run := &videoRun{Running: true, File: v.File, cancel: cancel}
	s.video = run
	go s.followVideo(ctx, src, v, run, s.sess, st.Phase)
	return nil
}

// followVideo reads the video and stores the result, unless the session has
// moved on. It holds readMu, which startVideoLocked took.
func (s *Server) followVideo(ctx context.Context, src follow.Source, v patterns.Video, run *videoRun, sess *session.Session, phase string) {
	rec := &recorder{Source: src, seen: func(n int, nits float64) {
		s.mu.Lock()
		run.Readings, run.Nits = n, nits
		s.mu.Unlock()
	}}
	res, err := follow.Follow(ctx, rec, v, func(st follow.Status) {
		s.mu.Lock()
		run.Status = st
		s.mu.Unlock()
	}, patterns.Videos(v.Format)...)
	s.mu.Lock()
	found := run.Found
	s.mu.Unlock()
	if err != nil {
		dir := ""
		if s.cfg.SessionDir != "" {
			dir = filepath.Join(s.cfg.SessionDir, "video")
		}
		if e := rec.save(dir, sess.ID, v.File, err.Error(), found); e != nil {
			log.Printf("keeping the readings of the video: %v", e)
		}
	}
	s.readMu.Unlock()
	run.cancel()
	s.mu.Lock()
	defer s.mu.Unlock()
	run.Running = false
	if s.video != run || s.sess != sess {
		return // stopped, or another session
	}
	if err == nil {
		if st := guide.Next(sess); st.Phase != phase {
			err = errors.New("the session moved on while the video was playing")
		} else {
			err = guide.AddVideo(sess, st, res)
		}
	}
	if err != nil {
		var slow follow.TooSlow
		var speed follow.WrongSpeed
		run.Error, run.TooSlow, run.BadSpeed = err.Error(), errors.As(err, &slow), errors.As(err, &speed)
		return
	}
	s.meterOK, s.video = "", nil
	s.advanceLocked()
}
