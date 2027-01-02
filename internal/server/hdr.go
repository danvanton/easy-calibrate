package server

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"

	"github.com/danvanton/easy-calibrate/internal/hdr"
	"github.com/danvanton/easy-calibrate/internal/meter"
	"github.com/danvanton/easy-calibrate/internal/session"
)

// profiling is correcting a monitor with a Windows color profile, in HDR or
// with HDR off (sdr), on this computer or as a demo.
type profiling struct {
	demo, sdr bool
	sys       hdr.System
	sim       *hdr.Sim // for the demo
	run       *hdr.Runner
}

func newProfiling(cfg Config) []*profiling {
	var out []*profiling
	for _, sdr := range []bool{false, true} {
		sys, sim, dir := hdr.NewSystem(sdr), hdr.NewSim(), "hdr"
		if sdr {
			sim, dir = hdr.NewSDRSim(), "sdr"
		}
		real := &profiling{sdr: sdr, sys: sys, run: hdr.NewRunner(sys, sdr, filepath.Join(cfg.SessionDir, dir))}
		real.run.Recover()
		demo := &profiling{demo: true, sdr: sdr, sys: sim, sim: sim, run: hdr.NewRunner(sim, sdr, "")}
		demo.run.Settle = cfg.SimDelay / 4
		out = append(out, real, demo)
	}
	return out
}

func (s *Server) profilingFor(demo, sdr bool) *profiling {
	for _, p := range s.profiling {
		if p.demo == demo && p.sdr == sdr {
			return p
		}
	}
	return nil // there is one for each
}

// profilingNow is the one that is going on, or nil.
func (s *Server) profilingNow() *profiling {
	for _, p := range s.profiling {
		if p.run.State().Phase != hdr.Idle {
			return p
		}
	}
	return nil
}

// hdrState is that calibration, as part of the page's state.
type hdrState struct {
	Supported bool        `json:"supported"`
	Demo      bool        `json:"demo"`
	Run       *hdr.State  `json:"run,omitempty"` // nil when none is going on
	Installed []installed `json:"installed"`
}

type installed struct {
	hdr.Installed
	SDR bool `json:"sdr"`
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

func (s *Server) hdrView() *hdrState {
	out := &hdrState{Supported: hdr.Supported, Installed: []installed{}}
	for _, p := range s.profiling {
		if !p.demo {
			for _, i := range p.run.Installed() {
				out.Installed = append(out.Installed, installed{i, p.sdr})
			}
		}
		if st := p.run.State(); st.Phase != hdr.Idle && out.Run == nil {
			st.Before, st.After = nil, nil // the page uses the results, which are smaller
			st.Guide = st.Guide.WithoutReadings()
			out.Run, out.Demo = &st, p.demo
		}
	}
	return out
}

func (s *Server) handleHDRDisplays(w http.ResponseWriter, r *http.Request) {
	if !isLocal(r) {
		fail(w, http.StatusForbidden, errHDRLocal)
		return
	}
	q := r.URL.Query()
	ds, err := s.profilingFor(q.Get("demo") != "", q.Get("sdr") != "").sys.Displays()
	if err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, ds)
}

var errHDRLocal = errors.New("a monitor can only be calibrated from the computer it is connected to")

// handleHDR takes the steps: begin, measure, apply, trim, compare, stop, close, undo,
// and those of setting up the monitor first: guide, mode, use-mode, open, tune,
// settle, next, back.
func (s *Server) handleHDR(w http.ResponseWriter, r *http.Request) {
	if !isLocal(r) {
		fail(w, http.StatusForbidden, errHDRLocal)
		return
	}
	var req struct {
		Demo    bool        `json:"demo"`
		SDR     bool        `json:"sdr"`
		Display string      `json:"display"`
		Meter   meterReq    `json:"meter"`
		Options hdr.Options `json:"options"`
		Before  bool        `json:"before"` // compare: without the correction

		// For setting up the monitor first.
		Guide  bool               `json:"guide"` // offer it
		Name   string             `json:"name"`  // a mode or another choice
		Open   []string           `json:"open"`
		At     int                `json:"at"`
		Values map[string]float64 `json:"values"`
		Top    float64            `json:"top"`
	}
	if err := decode(r, &req); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	p := s.profilingFor(req.Demo, req.SDR)
	run := p.run
	var err error
	switch r.PathValue("step") {
	case "begin":
		if err = s.beginHDR(r, p, req.Display, req.Options.Gamma, req.Meter); err == nil && req.Guide {
			run.OfferGuide()
		}
	case "measure":
		err = run.Measure()
	case "apply":
		err = run.Apply(req.Options)
	case "trim":
		err = run.TrimWhite(req.Options.Trim)
	case "stop":
		run.Stop()
	case "close":
		err = run.Close()
	case "guide":
		err = run.StartGuide()
	case "mode":
		err = run.TryMode(req.Name)
	case "use-mode":
		err = run.UseMode(req.Name)
	case "open":
		err = run.SetOpen(req.Open)
	case "tune":
		err = run.TryValues(req.At, req.Values, req.Name, req.Top)
	case "settle":
		err = run.SettleTask(req.At)
	case "next":
		err = run.NextTask(req.At, req.Name)
	case "back":
		err = run.BackGuide()
	case "compare":
		err = run.Compare(req.Display, req.Before)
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

func (s *Server) beginHDR(r *http.Request, p *profiling, display, gamma string, mr meterReq) error {
	if now := s.profilingNow(); now != nil && now != p {
		return errors.New("another calibration is open. Close it first")
	}
	var m meter.Meter = hdr.SimMeter{Sim: p.sim, Delay: s.cfg.SimDelay / 4}
	if !p.demo {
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
	if err := p.run.Begin(display, gamma, oneReading{m, s}); err != nil {
		_ = m.Close()
		return err
	}
	return nil
}
