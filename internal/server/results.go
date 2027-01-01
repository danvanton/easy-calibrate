package server

import (
	"errors"
	"io/fs"
	"log"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/danvanton/easy-calibrate/internal/guide"
	"github.com/danvanton/easy-calibrate/internal/hdr"
	"github.com/danvanton/easy-calibrate/internal/session"
)

// PastResult is a calibration from before, to look at again. It is read from
// the file the calibration was saved in, so older ones are there too.
type PastResult struct {
	ID   string    `json:"id"`
	Time time.Time `json:"time"` // when it began

	// One of these two.
	Run     *hdr.State   `json:"run,omitempty"`     // a monitor, corrected with a color profile
	Session *pastSession `json:"session,omitempty"` // a TV or monitor, step by step

	InUse bool `json:"inUse,omitempty"` // Run's correction is the one that is on now
}

type pastSession struct {
	Setup  session.Setup `json:"setup"`
	Done   bool          `json:"done"`
	Report Report        `json:"report"`
}

// sessionPrefix starts the ID of a PastResult with a Session. The others start
// with the mode, see modeOf.
const sessionPrefix = "session-"

func modeOf(p *profiling) string {
	if p.sdr {
		return "sdr-"
	}
	return "hdr-"
}

// pastRuns are the monitors corrected with a color profile. The demo's aren't
// saved.
func (s *Server) pastRuns() []*PastResult {
	var out []*PastResult
	for _, p := range s.profiling {
		if p.demo {
			continue
		}
		on := p.run.InUse()
		for _, st := range p.run.Past() {
			out = append(out, pastRun(p, st, on))
		}
	}
	return out
}

func pastRun(p *profiling, st hdr.State, on map[string]bool) *PastResult {
	return &PastResult{ID: modeOf(p) + st.ID, Time: st.Started(), Run: &st, InUse: st.Phase == hdr.Done && on[st.Profile]}
}

// openSession is the ID of the session going on, or "".
func (s *Server) openSession() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sess == nil {
		return ""
	}
	return s.sess.ID
}

// pastSession returns a step-by-step calibration, if it measured anything to
// report. The one still going on has its own page.
func (s *Server) pastSession(id, open string) (*PastResult, error) {
	if !profileID.MatchString(id) || id == open { // sessions are named the same way
		return nil, fs.ErrNotExist
	}
	sess, err := session.Load(filepath.Join(s.cfg.SessionDir, id+".json"))
	if err != nil {
		return nil, err
	}
	rep := BuildReport(sess)
	if rep.Before == nil && rep.After == nil {
		return nil, fs.ErrNotExist
	}
	return &PastResult{ID: sessionPrefix + id, Time: sess.Created,
		Session: &pastSession{Setup: sess.Setup, Done: sess.Phase == guide.PhaseDone, Report: rep}}, nil
}

// handleResults lists them, newest first, with only the scores.
func (s *Server) handleResults(w http.ResponseWriter, _ *http.Request) {
	out := append([]*PastResult{}, s.pastRuns()...)
	files, _ := filepath.Glob(filepath.Join(s.cfg.SessionDir, "*.json"))
	open := s.openSession()
	for _, f := range files {
		r, err := s.pastSession(strings.TrimSuffix(filepath.Base(f), ".json"), open)
		if err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				log.Printf("skipping a saved session: %v", err)
			}
			continue
		}
		out = append(out, r)
	}
	for _, r := range out {
		if r.Run != nil {
			r.Run.BeforeResult, r.Run.AfterResult, r.Run.Guide, r.Run.Notes = nil, nil, nil, nil
		} else {
			rep := r.Session.Report
			r.Session.Report = Report{Before: rep.Before, After: rep.After, ColorBefore: rep.ColorBefore, ColorAfter: rep.ColorAfter, PassDE: rep.PassDE}
		}
	}
	slices.SortStableFunc(out, func(a, b *PastResult) int { return b.Time.Compare(a.Time) })
	writeJSON(w, out)
}

// handleResult returns one of them with everything on its page.
func (s *Server) handleResult(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var found *PastResult
	err := error(fs.ErrNotExist)
	if name, ok := strings.CutPrefix(id, sessionPrefix); ok {
		found, err = s.pastSession(name, s.openSession())
	}
	for _, p := range s.profiling {
		if name, ok := strings.CutPrefix(id, modeOf(p)); ok && !p.demo {
			var st hdr.State
			if st, err = p.run.PastRun(name); err == nil {
				found = pastRun(p, st, p.run.InUse())
			}
		}
	}
	switch {
	case errors.Is(err, fs.ErrNotExist):
		fail(w, http.StatusNotFound, errors.New("there are no saved results for that calibration"))
	case err != nil:
		fail(w, http.StatusInternalServerError, err)
	default:
		writeJSON(w, found)
	}
}
