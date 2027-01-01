package server

import (
	"context"
	"errors"
	"net/http"

	"github.com/danvanton/easy-calibrate/internal/hdr"
	"github.com/danvanton/easy-calibrate/internal/meter"
	"github.com/danvanton/easy-calibrate/internal/session"
)

// hdrState is the HDR monitor calibration, as part of the page's state.
type hdrState struct {
	Supported bool            `json:"supported"`
	Demo      bool            `json:"demo"`
	Run       *hdr.State      `json:"run,omitempty"` // nil when none is going on
	Installed []hdr.Installed `json:"installed"`
}

// oneReading takes turns with everything else that reads the meter.
type oneReading struct {
	meter.Meter
	s *Server
}

func (m oneReading) Read(ctx context.Context) (meter.Reading, error) {
	m.s.readMu.Lock()
	defer m.s.readMu.Unlock()
	return m.Meter.Read(ctx)
}

// hdrRunner is the one for the demo, or for this computer's own monitors.
func (s *Server) hdrRunner(demo bool) *hdr.Runner {
	if demo {
		return s.hdrDemo
	}
	return s.hdrReal
}

func (s *Server) hdrView() *hdrState {
	out := &hdrState{Supported: hdr.Supported, Installed: s.hdrReal.Installed()}
	for _, demo := range []bool{true, false} {
		if st := s.hdrRunner(demo).State(); st.Phase != hdr.Idle {
			st.Before, st.After = nil, nil // the page uses the results, which are smaller
			out.Run, out.Demo = &st, demo
			break
		}
	}
	return out
}

func (s *Server) handleHDRDisplays(w http.ResponseWriter, r *http.Request) {
	if !isLocal(r) {
		fail(w, http.StatusForbidden, errHDRLocal)
		return
	}
	var sys hdr.System = s.hdrSystem
	if r.URL.Query().Get("demo") != "" {
		sys = s.hdrSim
	}
	ds, err := sys.Displays()
	if err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, ds)
}

var errHDRLocal = errors.New("a monitor can only be calibrated from the computer it is connected to")

// handleHDR takes the steps: begin, measure, apply, trim, stop, close, undo.
func (s *Server) handleHDR(w http.ResponseWriter, r *http.Request) {
	if !isLocal(r) {
		fail(w, http.StatusForbidden, errHDRLocal)
		return
	}
	var req struct {
		Demo    bool        `json:"demo"`
		Display string      `json:"display"`
		Meter   meterReq    `json:"meter"`
		Options hdr.Options `json:"options"`
	}
	if err := decode(r, &req); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	run := s.hdrRunner(req.Demo)
	var err error
	switch r.PathValue("step") {
	case "begin":
		err = s.beginHDR(r, run, req.Display, req.Demo, req.Meter)
	case "measure":
		err = run.Measure()
	case "apply":
		err = run.Apply(req.Options)
	case "trim":
		err = run.TrimWhite(req.Options.Trim)
	case "stop":
		run.Stop()
	case "close":
		run.Close()
	case "undo":
		err = run.UndoNow(req.Display)
	default:
		http.NotFound(w, r)
		return
	}
	if err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) beginHDR(r *http.Request, run *hdr.Runner, display string, demo bool, mr meterReq) error {
	if s.hdrRunner(!demo).State().Phase != hdr.Idle {
		return errors.New("another calibration is open. Close it first")
	}
	var m meter.Meter = hdr.SimMeter{Sim: s.hdrSim, Delay: s.cfg.SimDelay / 4}
	if !demo {
		if mr.Kind == "sim" {
			return errors.New("the demo doesn't work with a real monitor")
		}
		var err error
		if m, _, err = s.openMeter(r, mr, session.Setup{}); err != nil {
			return err
		}
	}
	s.mu.Lock()
	if s.sess != nil {
		s.mu.Unlock()
		return errors.New("end the other calibration first")
	}
	s.mu.Unlock()
	if err := run.Begin(display, oneReading{m, s}); err != nil {
		_ = m.Close()
		return err
	}
	return nil
}
