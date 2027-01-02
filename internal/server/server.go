// Package server is the controller's HTTP API and serves the web UI.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"math"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/danvanton/easy-calibrate/internal/guide"
	"github.com/danvanton/easy-calibrate/internal/meter"
	"github.com/danvanton/easy-calibrate/internal/patterns"
	"github.com/danvanton/easy-calibrate/internal/session"
	"github.com/danvanton/easy-calibrate/internal/tvs"
)

// Config is fixed at start-up.
type Config struct {
	SessionDir string
	Spotread   meter.SpotreadConfig // defaults from flags
	FFmpeg     string
	Version    string
	SimDelay   time.Duration // how long a demo reading takes (default 400 ms)
	Quit       func()        // stops the app; no Quit button if nil
}

// Server holds the one active session and meter.
type Server struct {
	cfg Config
	ui  fs.FS

	mu      sync.Mutex
	sess    *session.Session
	m       meter.Meter
	simTV   *meter.SimTV
	meterOK string // error text of the last meter failure, "" if fine
	job     *patternJob
	video   *videoRun // being read, or how the last one failed

	unfinished *session.Session // from an earlier run of the app, not opened

	readMu sync.Mutex // one meter reading at a time

	// Correcting a monitor with a Windows color profile.
	profiling []*profiling
}

type patternJob struct {
	Running  bool              `json:"running"`
	Progress patterns.Progress `json:"progress"`
	OutDir   string            `json:"outDir"`
	Error    string            `json:"error,omitempty"`
	Done     bool              `json:"done"`
	cancel   context.CancelFunc
}

// New creates the server. If the latest session isn't finished, the page asks
// whether to go on with it.
func New(cfg Config, ui fs.FS) *Server {
	if cfg.SimDelay == 0 {
		cfg.SimDelay = 400 * time.Millisecond
	}
	s := &Server{cfg: cfg, ui: ui}
	s.profiling = newProfiling(cfg)
	if sess, err := session.Latest(cfg.SessionDir); err == nil && sess != nil && sess.Phase != guide.PhaseDone && !sess.Ended {
		s.unfinished = sess
	}
	return s
}

// advanceLocked moves the session on to the next step that needs the user
// (phases can finish without new input) and saves it. Call with s.mu held,
// after every change to the session.
func (s *Server) advanceLocked() {
	if s.sess == nil {
		return
	}
	guide.Next(s.sess)
	if err := s.sess.Save(); err != nil {
		log.Printf("saving session: %v", err)
	}
}

// Handler returns the HTTP handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/hello", handleHello)
	mux.HandleFunc("GET /api/state", s.handleState)
	mux.HandleFunc("POST /api/quit", s.handleQuit)
	mux.HandleFunc("POST /api/session", s.handleNewSession)
	mux.HandleFunc("POST /api/session/close", s.handleCloseSession)
	mux.HandleFunc("POST /api/session/{id}/resume", s.handleResume)
	mux.HandleFunc("POST /api/session/{id}/end", s.handleEndUnfinished)
	mux.HandleFunc("POST /api/read", s.handleRead)
	mux.HandleFunc("POST /api/redo", s.handleRedo)
	mux.HandleFunc("POST /api/end", s.handleEnd)
	mux.HandleFunc("POST /api/adjust", s.handleAdjust)
	mux.HandleFunc("POST /api/skip", s.handleSkip)
	mux.HandleFunc("POST /api/prep", s.handlePrep)
	mux.HandleFunc("POST /api/fine", s.handleFine)
	mux.HandleFunc("POST /api/finder", s.handleFinder)
	mux.HandleFunc("POST /api/touchup", s.handleTouchUp)
	mux.HandleFunc("POST /api/video/{action}", s.handleVideo)
	mux.HandleFunc("POST /api/meter/test", s.handleMeterTest)
	mux.HandleFunc("POST /api/meter/types", s.handleMeterTypes)
	mux.HandleFunc("POST /api/meter/correction", s.handleCorrection)
	mux.HandleFunc("POST /api/meter/driver", s.handleMeterDriver)
	mux.HandleFunc("POST /api/meter/vendor-data", s.handleVendorData)
	mux.HandleFunc("POST /api/patterns", s.handlePatterns)
	mux.HandleFunc("POST /api/patterns/cancel", s.handlePatternsCancel)
	mux.HandleFunc("GET /api/report", s.handleReport)
	mux.HandleFunc("GET /api/profiles", s.handleProfiles)
	mux.HandleFunc("POST /api/profiles", s.handleNewProfile)
	mux.HandleFunc("POST /api/profiles/{id}", s.handleEditProfile)
	mux.HandleFunc("POST /api/profiles/{id}/delete", s.handleDeleteProfile)
	mux.HandleFunc("GET /api/results", s.handleResults)
	mux.HandleFunc("GET /api/results/{id}", s.handleResult)
	mux.HandleFunc("GET /api/tv", s.handleTV)
	mux.HandleFunc("GET /api/hdr/displays", s.handleHDRDisplays)
	mux.HandleFunc("POST /api/hdr/{step}", s.handleHDR)
	mux.Handle("/", http.FileServer(http.FS(s.ui)))
	return securityHeaders(mux)
}

func securityHeaders(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Refuse requests addressed to a domain name (DNS rebinding: a web
		// page points its own domain at this computer, and the browser then
		// treats its requests as same-origin and local).
		if !allowedHost(r.Host) {
			http.Error(w, "unexpected Host header; open Easy Calibrate at its IP address or localhost", http.StatusForbidden)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: blob:; style-src 'self' 'unsafe-inline'")
		w.Header().Set("Cache-Control", "no-store")
		// Refuse cross-site POSTs (a web page in the user's browser poking the controller).
		if r.Method == http.MethodPost {
			if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
				http.Error(w, "cross-site request refused", http.StatusForbidden)
				return
			}
			if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
				http.Error(w, "cross-origin request refused", http.StatusForbidden)
				return
			}
		}
		h.ServeHTTP(w, r)
	})
}

// allowedHost accepts localhost and IP addresses, with or without a port. A
// rebinding attack needs a domain name in the Host header, so this is enough.
func allowedHost(host string) bool {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	if strings.EqualFold(host, "localhost") {
		return true
	}
	return net.ParseIP(host) != nil
}

// isLocal reports whether the request comes from this computer. Settings that
// name programs or folders can only be changed locally, so a phone on the
// network can drive a calibration but not run arbitrary programs.
func isLocal(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

func decode(r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(nil, r.Body, 1<<20)
	return json.NewDecoder(r.Body).Decode(v)
}

// helloApp is how a second copy recognizes that the app is already running.
const helloApp = "easy-calibrate"

func handleHello(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, map[string]string{"app": helloApp})
}

// Running reports whether Easy Calibrate already answers at addr (host:port).
func Running(addr string) bool {
	// No proxy: this only ever asks this computer.
	c := http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	resp, err := c.Get("http://" + addr + "/api/hello")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	var v struct {
		App string `json:"app"`
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 1024)).Decode(&v) == nil && v.App == helloApp
}

// handleQuit stops the app. Everything is already saved after each step.
func (s *Server) handleQuit(w http.ResponseWriter, r *http.Request) {
	if !isLocal(r) || s.cfg.Quit == nil {
		fail(w, http.StatusForbidden, errors.New("quit Easy Calibrate on the computer running it"))
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
	s.cfg.Quit()
}

// Close stops a pattern job in progress and lets go of the meter.
func (s *Server) Close() {
	for _, p := range s.profiling {
		if err := p.run.Close(); err != nil {
			log.Print(err)
		}
	}
	s.mu.Lock()
	s.stopVideoLocked()
	m := s.m
	s.m = nil
	if s.job != nil && s.job.cancel != nil {
		s.job.cancel()
	}
	s.mu.Unlock()
	if m != nil {
		_ = m.Close()
	}
}

// unfinished is what the page says about the session it asks about.
type unfinished struct {
	ID      string        `json:"id"`
	Updated time.Time     `json:"updated"`
	Setup   session.Setup `json:"setup"`
	Title   string        `json:"title"` // of the step it was at
}

type stateResp struct {
	Version    string            `json:"version"`
	Session    *session.Session  `json:"session"`
	Unfinished *unfinished       `json:"unfinished,omitempty"` // to ask about, while no session is open
	Step       *guide.Step       `json:"step"`
	Meter      string            `json:"meter"`
	MeterError string            `json:"meterError,omitempty"`
	Job        *patternJob       `json:"job"`
	Video      *videoRun         `json:"video,omitempty"`
	Local      bool              `json:"local"`
	CanQuit    bool              `json:"canQuit"`
	Tools      map[string]string `json:"tools"`
	Defaults   map[string]any    `json:"defaults"`
	StopText   map[string]string `json:"stopText"`
	Redo       []int             `json:"redo"`           // IDs of the readings that can be redone, newest first
	Note       string            `json:"note,omitempty"` // worth knowing about the newest reading; nothing waits for it
	Graph      *Graph            `json:"graph,omitempty"`
	HDR        *hdrState         `json:"hdr,omitempty"` // only on the computer itself
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	resp := stateResp{Version: s.cfg.Version, Job: s.job, Video: s.video, Local: isLocal(r), CanQuit: isLocal(r) && s.cfg.Quit != nil, MeterError: s.meterOK,
		Tools: map[string]string{}, StopText: map[string]string{}}
	if p, err := meter.FindSpotread(s.cfg.Spotread.Path); err == nil {
		resp.Tools["spotread"] = p
	}
	if p, err := patterns.FindFFmpeg(s.cfg.FFmpeg); err == nil {
		resp.Tools["ffmpeg"] = p
	}
	if p := meter.DriverInstaller(); p != "" {
		resp.Tools["driver"] = p
	}
	if resp.Local {
		resp.HDR = s.hdrView()
	}
	home, _ := os.UserHomeDir()
	resp.Defaults = map[string]any{
		"patternDir":   filepath.Join(home, "EasyCalibrate patterns"),
		"spotreadMode": string(meter.DefaultMode()),
	}
	if s.sess != nil {
		// Work out the step on a copy: a GET never changes or saves the
		// session. The POST handlers advance it (see advanceLocked).
		view, err := s.sess.Clone()
		if err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
		st := guide.Next(view)
		st.ReadsNext = guide.ReadsNext(view, st)
		resp.Session, resp.Step, resp.Redo, resp.Note = view, &st, guide.Redoable(view), guide.Words(view, guide.BrightNote(view))
		view.Undo = nil // only needed here
		resp.Graph = BuildGraph(view)
		if st.Prep != nil && view.Setup.MeterKind == "sim" && (st.Prep.Setting != session.Gamma || view.Setup.Format != patterns.HDR10) {
			st.Prep.Options = meter.Demo.Choices[st.Prep.Setting]
		}
		for k, v := range view.Stops {
			if phase, _, _ := strings.Cut(k, "/"); guide.IsPrep(phase) {
				continue // each screen of the setup says what it found
			}
			resp.StopText[k] = guide.Words(view, guide.StopMessage(v))
		}
	}
	if u := s.unfinished; u != nil && s.sess == nil {
		if view, err := u.Clone(); err == nil {
			resp.Unfinished = &unfinished{ID: u.ID, Updated: u.Updated, Setup: u.Setup, Title: guide.Next(view).Title}
		}
	}
	if s.m != nil {
		resp.Meter = s.m.Describe()
	}
	writeJSON(w, resp)
}

type meterReq struct {
	Kind        string `json:"kind"` // spotread or sim
	Path        string `json:"path"`
	Screen      string `json:"screen"` // kind of screen, such as "qled"
	DisplayType string `json:"displayType"`
	TypeName    string `json:"typeName"` // the meter's own name for DisplayType
	Correction  string `json:"correction"`
	Mode        string `json:"mode"`
}

type newSessionReq struct {
	Setup session.Setup `json:"setup"`
	Meter meterReq      `json:"meter"`
}

// newSim is the demo's pretend TV or monitor.
func newSim(su session.Setup) *meter.SimTV {
	if su.Monitor {
		return meter.NewSimMonitor()
	}
	return meter.NewSimTV(su.Format == patterns.HDR10)
}

func (s *Server) openMeter(r *http.Request, req meterReq, su session.Setup) (meter.Meter, *meter.SimTV, error) {
	if req.Kind == "sim" {
		tv := newSim(su)
		return &meter.SimMeter{TV: tv, Delay: s.cfg.SimDelay}, tv, nil
	}
	cfg := s.cfg.Spotread
	if req.Path != "" || req.Correction != "" {
		if !isLocal(r) {
			return nil, nil, errors.New("the spotread path and correction file can only be set on the computer running Easy Calibrate")
		}
		if req.Path != "" {
			cfg.Path = req.Path
		}
		if req.Correction != "" {
			cfg.Correction = req.Correction
		}
	}
	if req.DisplayType != "" {
		cfg.DisplayType = req.DisplayType
	}
	cfg.Screen = req.Screen
	if req.Mode != "" {
		cfg.Mode = meter.Mode(req.Mode)
	}
	m, err := meter.NewSpotread(cfg)
	return m, nil, err
}

var errLocalOnly = errors.New("meter setup can only be done on the computer running Easy Calibrate")

func (s *Server) handleMeterDriver(w http.ResponseWriter, r *http.Request) {
	if !isLocal(r) {
		fail(w, http.StatusForbidden, errLocalOnly)
		return
	}
	if err := meter.InstallDriver(); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) handleVendorData(w http.ResponseWriter, r *http.Request) {
	if !isLocal(r) {
		fail(w, http.StatusForbidden, errLocalOnly)
		return
	}
	var req struct {
		File string `json:"file"`
		Path string `json:"path"` // spotread, if set in Setup
	}
	if err := decode(r, &req); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	hint := s.cfg.Spotread.Path
	if req.Path != "" {
		hint = req.Path
	}
	if err := meter.InstallVendorData(r.Context(), hint, req.File); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) handleNewSession(w http.ResponseWriter, r *http.Request) {
	var req newSessionReq
	if err := decode(r, &req); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	req.Setup.Normalize()
	if _, err := patterns.ParseFormat(string(req.Setup.Format)); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if req.Setup.Monitor && req.Setup.Format != patterns.SDR {
		fail(w, http.StatusBadRequest, errors.New("monitors are calibrated in HDR on a page of their own"))
		return
	}
	if s.profilingNow() != nil {
		fail(w, http.StatusConflict, errors.New("close the other calibration first"))
		return
	}
	m, tv, err := s.openMeter(r, req.Meter, req.Setup)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	ends := session.EndsOf(s.cfg.SessionDir, req.Setup)
	s.mu.Lock()
	s.stopVideoLocked()
	old := s.m
	s.m, s.simTV, s.meterOK = m, tv, ""
	req.Setup.Meter = m.Describe()
	req.Setup.MeterKind, req.Setup.MeterPath = req.Meter.Kind, req.Meter.Path
	req.Setup.Screen, req.Setup.TypeName = req.Meter.Screen, req.Meter.TypeName
	req.Setup.DisplayType, req.Setup.Correction, req.Setup.MeterMode = req.Meter.DisplayType, req.Meter.Correction, req.Meter.Mode
	if tv != nil {
		// The simulated TV's own menu values.
		for c, v := range map[string]float64{session.Brightness: tv.Bright, session.Contrast: tv.Contrast} {
			if _, ok := req.Setup.Controls[c]; !ok {
				req.Setup.Controls[c] = v
			}
		}
		if req.Setup.Monitor && req.Setup.Color {
			for _, color := range patterns.ColorNames {
				for _, c := range req.Setup.ColorControls(color) {
					req.Setup.Controls[c] += 0 // where it starts
				}
			}
		}
	}
	s.endUnfinishedLocked()
	s.sess = session.New(req.Setup, s.cfg.SessionDir)
	s.sess.Ends = ends
	s.syncSimLocked()
	guide.Begin(s.sess)
	s.advanceLocked()
	resp := map[string]string{"id": s.sess.ID, "path": s.sess.Path()}
	s.mu.Unlock()
	// Closing waits for a reading in progress, so do it without the lock.
	if old != nil {
		_ = old.Close()
	}
	writeJSON(w, resp)
}

func (s *Server) handleCloseSession(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.stopVideoLocked()
	if s.sess != nil {
		s.sess.Ended = true // or the app would ask about it at the next start
		if err := s.sess.Save(); err != nil {
			log.Printf("saving session: %v", err)
		}
	}
	s.sess = nil
	old := s.m
	s.m, s.simTV = nil, nil
	s.mu.Unlock()
	if old != nil {
		_ = old.Close()
	}
	writeJSON(w, map[string]bool{"ok": true})
}

var errNotUnfinished = errors.New("that calibration isn't waiting any more. Reload the page")

// handleResume goes on with the unfinished session.
func (s *Server) handleResume(w http.ResponseWriter, r *http.Request) {
	if s.profilingNow() != nil {
		fail(w, http.StatusConflict, errors.New("close the other calibration first"))
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sess != nil || s.unfinished == nil || s.unfinished.ID != r.PathValue("id") {
		fail(w, http.StatusConflict, errNotUnfinished)
		return
	}
	s.sess, s.unfinished = s.unfinished, nil
	s.advanceLocked()
	writeJSON(w, map[string]bool{"ok": true})
}

// handleEndUnfinished puts it away. Its file stays.
func (s *Server) handleEndUnfinished(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.unfinished == nil || s.unfinished.ID != r.PathValue("id") {
		fail(w, http.StatusConflict, errNotUnfinished)
		return
	}
	s.endUnfinishedLocked()
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) endUnfinishedLocked() {
	if s.unfinished == nil {
		return
	}
	s.unfinished.Ended = true
	if err := s.unfinished.Save(); err != nil {
		log.Printf("saving session: %v", err)
	}
	s.unfinished = nil
}

// ensureMeterLocked reopens the meter for a resumed session, with the
// settings chosen when the session was set up.
func (s *Server) ensureMeterLocked() error {
	if s.m != nil || s.sess == nil {
		return nil
	}
	su := s.sess.Setup
	if su.MeterKind == "sim" {
		s.simTV = newSim(su)
		for _, a := range s.sess.Adjustments {
			if a.ChoiceAfter != "" {
				s.simTV.Choose(a.Control, a.ChoiceAfter)
				continue
			}
			after := a.After
			if a.Recorded != nil { // corrected later, but this is what the simulation was told
				after = *a.Recorded
			}
			s.simTV.Adjust(a.Control, after-a.Before)
		}
		s.syncSimLocked()
		s.m = &meter.SimMeter{TV: s.simTV, Delay: s.cfg.SimDelay}
		return nil
	}
	cfg := s.cfg.Spotread
	if su.MeterPath != "" {
		cfg.Path = su.MeterPath
	}
	if su.DisplayType != "" {
		cfg.DisplayType = su.DisplayType
	}
	if su.Correction != "" {
		cfg.Correction = su.Correction
	}
	cfg.Screen = su.Screen
	if su.MeterMode != "" {
		cfg.Mode = meter.Mode(su.MeterMode)
	}
	m, err := meter.NewSpotread(cfg)
	if err != nil {
		return err
	}
	s.m = m
	return nil
}

func (s *Server) handleRead(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Level *float64 `json:"level"`
		Color string   `json:"color"`
	}
	_ = decode(r, &req)

	s.mu.Lock()
	if s.sess == nil {
		s.mu.Unlock()
		fail(w, http.StatusConflict, errors.New("no session: finish Setup first"))
		return
	}
	if s.videoRunning() {
		s.mu.Unlock()
		fail(w, http.StatusConflict, errVideoRunning)
		return
	}
	if err := s.ensureMeterLocked(); err != nil {
		s.mu.Unlock()
		fail(w, http.StatusServiceUnavailable, err)
		return
	}
	st := guide.Next(s.sess)
	if st.Kind != "read" || st.Patch == nil {
		s.mu.Unlock()
		fail(w, http.StatusConflict, fmt.Errorf("the current step is %q, not a reading", st.Kind))
		return
	}
	patch := *st.Patch
	s.video = nil // what went wrong with it no longer matters
	if s.sess.Setup.Monitor && req.Level == nil {
		s.mu.Unlock()
		fail(w, http.StatusConflict, errors.New("a monitor is read by the page that shows the patterns"))
		return
	}
	if req.Level != nil && (math.Abs(*req.Level-patch.Level) > 0.01 || req.Color != patch.Color) {
		s.mu.Unlock()
		fail(w, http.StatusConflict, fmt.Errorf("expected a reading of %s", patch.Name))
		return
	}
	m, tv, sess := s.m, s.simTV, s.sess
	phase, cycle := st.Phase, st.Cycle
	s.mu.Unlock()

	if tv != nil {
		tv.ShowColor(patch.Signal, patch.Color, patch.Rel)
	}
	s.readMu.Lock()
	rd, err := m.Read(r.Context())
	s.readMu.Unlock()

	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.meterOK = err.Error()
		fail(w, http.StatusBadGateway, err)
		return
	}
	s.meterOK = ""
	if s.sess != sess || s.sess.Phase != phase || s.sess.Cycle != cycle {
		fail(w, http.StatusConflict, errors.New("the session moved on while reading; read again"))
		return
	}
	saved := s.sess.AddReading(session.Reading{
		Phase: phase, Cycle: cycle, Level: patch.Level, Color: patch.Color, XYZ: rd.XYZ, Raw: rd.Raw, Time: rd.Time,
		Eval:    guide.Evaluate(s.sess, patch, rd.XYZ),
		Warning: guide.Words(s.sess, guide.PatternWarning(s.sess, patch, rd.XYZ)),
		Choice:  guide.PrepChoice(s.sess, phase),
	})
	guide.Rescore(s.sess, saved)
	s.advanceLocked()
	writeJSON(w, saved)
}

// handleRedo discards a reading, so that it is the next step again.
func (s *Server) handleRedo(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID int `json:"id"`
	}
	if err := decode(r, &req); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sess == nil {
		fail(w, http.StatusConflict, errors.New("no session"))
		return
	}
	if s.videoRunning() {
		fail(w, http.StatusConflict, errVideoRunning)
		return
	}
	if err := guide.Redo(s.sess, req.ID); err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	s.advanceLocked()
	writeJSON(w, map[string]bool{"ok": true})
}

type change struct {
	Control string  `json:"control"`
	Value   float64 `json:"value"`
	Choice  string  `json:"choice"` // for settings picked by name, instead of Value
}

// handleAdjust logs menu changes the user made, or corrects recorded values.
func (s *Server) handleAdjust(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Control string  `json:"control"`
		Value   float64 `json:"value"`
		// Several changes made together, instead of the one above.
		Changes []change `json:"changes"`
		// Correction: the TV already showed these values; nothing was changed.
		Correction bool `json:"correction"`
	}
	if err := decode(r, &req); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sess == nil {
		fail(w, http.StatusConflict, errors.New("no session"))
		return
	}
	if s.videoRunning() {
		fail(w, http.StatusConflict, errVideoRunning)
		return
	}
	changes := req.Changes
	if len(changes) == 0 {
		changes = []change{{Control: req.Control, Value: req.Value}}
	}
	for i := range changes {
		if changes[i].Control = s.sess.ControlName(changes[i].Control); changes[i].Control == "" {
			fail(w, http.StatusBadRequest, errors.New("control name is empty"))
			return
		}
		if c := &changes[i]; s.sess.Setup.Format != patterns.HDR10 && strings.EqualFold(c.Control, session.Gamma) {
			c.Control = session.Gamma
			if c.Choice == "" && len(req.Changes) == 0 { // logged by hand, as a number
				c.Choice = strconv.FormatFloat(c.Value, 'f', -1, 64)
			}
		}
	}
	view, err := s.sess.Clone()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	suggested, choices := map[string]float64{}, map[string]string{}
	for _, sg := range guide.Next(view).Changes {
		suggested[sg.Control], choices[sg.Control] = sg.To, sg.Choice
	}
	// The simulated TV needs the meter open to follow the changes.
	if s.sess.Setup.MeterKind == "sim" {
		if err := s.ensureMeterLocked(); err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
	}
	for _, c := range changes {
		if c.Control == session.Gamma && s.sess.Setup.Format != patterns.HDR10 {
			if req.Correction {
				err = s.sess.CorrectChoice(c.Control, c.Choice)
			} else if _, err = s.sess.AddChoice(c.Control, c.Choice, choices[c.Control] != "" && choices[c.Control] == strings.TrimSpace(c.Choice)); err == nil && s.simTV != nil {
				s.simTV.Choose(c.Control, strings.TrimSpace(c.Choice))
			}
		} else if req.Correction {
			err = s.sess.Correct(c.Control, c.Value)
		} else {
			to, ok := suggested[c.Control]
			var a session.Adjustment
			a, err = s.sess.AddAdjustment(c.Control, c.Value, ok && to == c.Value)
			if s.simTV != nil {
				s.simTV.Adjust(c.Control, c.Value-a.Before)
			}
		}
		if err != nil {
			fail(w, http.StatusBadRequest, err)
			return
		}
	}
	s.advanceLocked()
	writeJSON(w, map[string]bool{"ok": true})
}

// handleEnd notes that the TV's menu stops before the value the app asked for.
func (s *Server) handleEnd(w http.ResponseWriter, r *http.Request) {
	var req change
	if err := decode(r, &req); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sess == nil {
		fail(w, http.StatusConflict, errors.New("no session"))
		return
	}
	if s.videoRunning() {
		fail(w, http.StatusConflict, errVideoRunning)
		return
	}
	if err := guide.StopsAt(s.sess, req.Control, req.Value); err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	s.advanceLocked()
	writeJSON(w, map[string]bool{"ok": true})
}

// handleSkip leaves the current color or gray step as it is, or all that
// remain (a TV may not offer every control in every picture mode).
func (s *Server) handleSkip(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Phase string `json:"phase"`
		All   bool   `json:"all"`
	}
	if err := decode(r, &req); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sess == nil {
		fail(w, http.StatusConflict, errors.New("no session"))
		return
	}
	if s.videoRunning() {
		fail(w, http.StatusConflict, errVideoRunning)
		return
	}
	if err := guide.Skip(s.sess, req.Phase, req.All); err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	s.advanceLocked()
	writeJSON(w, map[string]bool{"ok": true})
}

// syncSimLocked sets the demo TV to the choices entered in the guided setup.
func (s *Server) syncSimLocked() {
	if s.simTV == nil || s.sess == nil || !s.sess.Setup.Guided {
		return
	}
	if s.simTV.Gammas == nil {
		s.simTV.Gammas = meter.Demo.Gammas
	}
	s.simTV.Presets = meter.Demo.Presets
	for _, name := range []string{session.Preset, session.Gamma} {
		s.simTV.Choose(name, s.sess.Choice(name))
	}
}

// handlePrep answers a screen of the guided setup.
func (s *Server) handlePrep(w http.ResponseWriter, r *http.Request) {
	var req guide.PrepAnswer
	if err := decode(r, &req); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sess == nil {
		fail(w, http.StatusConflict, errors.New("no session"))
		return
	}
	if s.videoRunning() {
		fail(w, http.StatusConflict, errVideoRunning)
		return
	}
	if err := guide.AnswerPrep(s.sess, req); err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	s.syncSimLocked()
	s.advanceLocked()
	writeJSON(w, map[string]bool{"ok": true})
}

// handleFine starts fine-tuning the grays with the TV's 10- or 20-point white
// balance, or with 0 points carries on without it.
func (s *Server) handleFine(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Points int `json:"points"`
	}
	if err := decode(r, &req); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sess == nil {
		fail(w, http.StatusConflict, errors.New("no session"))
		return
	}
	if s.videoRunning() {
		fail(w, http.StatusConflict, errVideoRunning)
		return
	}
	if err := guide.ChooseFine(s.sess, req.Points); err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	s.advanceLocked()
	writeJSON(w, map[string]bool{"ok": true})
}

// handleFinder answers whether to find what each fine-tuning control changes.
func (s *Server) handleFinder(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Run bool `json:"run"`
	}
	if err := decode(r, &req); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sess == nil {
		fail(w, http.StatusConflict, errors.New("no session"))
		return
	}
	if err := guide.ChooseFinder(s.sess, req.Run); err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	s.advanceLocked()
	writeJSON(w, map[string]bool{"ok": true})
}

// handleTouchUp answers whether to touch up the colors that got worse.
func (s *Server) handleTouchUp(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Run bool `json:"run"`
	}
	if err := decode(r, &req); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sess == nil {
		fail(w, http.StatusConflict, errors.New("no session"))
		return
	}
	if err := guide.ChooseTouchUp(s.sess, req.Run); err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	s.advanceLocked()
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) handleMeterTest(w http.ResponseWriter, r *http.Request) {
	var req meterReq
	_ = decode(r, &req)
	m, tv, err := s.openMeter(r, req, session.Setup{Format: patterns.SDR})
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.mu.Lock()
	running := s.videoRunning()
	s.mu.Unlock()
	if running {
		_ = m.Close()
		fail(w, http.StatusConflict, errVideoRunning)
		return
	}
	// Only one program can hold the meter. A session's spotread keeps it
	// open between readings, so release it; the next session reading
	// reopens it. readMu stays held until the test meter is closed again.
	s.readMu.Lock()
	if _, real := m.(*meter.Spotread); real {
		s.mu.Lock()
		old, isSpot := s.m.(*meter.Spotread)
		if isSpot {
			s.m = nil
		}
		s.mu.Unlock()
		if isSpot {
			_ = old.Close()
		}
	}
	if tv != nil {
		tv.Show(1)
	}
	rd, err := m.Read(r.Context())
	_ = m.Close()
	s.readMu.Unlock()
	if err != nil {
		fail(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, map[string]any{"reading": rd, "meter": m.Describe()})
}

func (s *Server) handlePatterns(w http.ResponseWriter, r *http.Request) {
	var req struct {
		OutDir  string  `json:"outDir"`
		Format  string  `json:"format"`
		Step    float64 `json:"step"`
		Color   bool    `json:"color"`
		Window  float64 `json:"window"` // percent
		Minutes float64 `json:"minutes"`
		Width   int     `json:"width"`
		Height  int     `json:"height"`
		Hold    float64 `json:"hold"` // seconds per pattern in the videos with all of them
	}
	if err := decode(r, &req); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if !isLocal(r) {
		fail(w, http.StatusForbidden, errors.New("pattern files can only be made on the computer running Easy Calibrate"))
		return
	}
	f, err := patterns.ParseFormat(req.Format)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if req.OutDir == "" {
		fail(w, http.StatusBadRequest, errors.New("choose a folder for the pattern files"))
		return
	}
	o := patterns.Options{
		Format: f, Step: req.Step, Color: req.Color, Width: req.Width, Height: req.Height,
		Window: req.Window / 100, Duration: time.Duration(req.Minutes * float64(time.Minute)),
		OutDir: req.OutDir, FFmpeg: s.cfg.FFmpeg, Verify: true, Videos: true, Hold: req.Hold,
	}
	s.mu.Lock()
	if s.job != nil && s.job.Running {
		s.mu.Unlock()
		fail(w, http.StatusConflict, errors.New("pattern files are already being made"))
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	job := &patternJob{Running: true, OutDir: req.OutDir, cancel: cancel}
	s.job = job
	s.mu.Unlock()

	go func() {
		_, err := patterns.Generate(ctx, o, func(p patterns.Progress) {
			s.mu.Lock()
			job.Progress = p
			s.mu.Unlock()
		})
		s.mu.Lock()
		job.Running, job.Done = false, err == nil
		if err != nil {
			job.Error = err.Error()
		}
		s.mu.Unlock()
	}()
	writeJSON(w, map[string]bool{"started": true})
}

func (s *Server) handlePatternsCancel(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.job != nil && s.job.cancel != nil {
		s.job.cancel()
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// handleTV returns the menu directions for a TV name, or null without any.
func (s *Server) handleTV(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, tvs.Find(r.URL.Query().Get("name")))
}

func (s *Server) handleReport(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sess == nil {
		fail(w, http.StatusNotFound, errors.New("no session"))
		return
	}
	writeJSON(w, BuildReport(s.sess))
}
