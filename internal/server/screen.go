package server

import (
	"errors"
	"io"
	"net/http"
	"path/filepath"

	"github.com/danvanton/easy-calibrate/internal/meter"
)

// handleMeterTypes lists what the meter that is plugged in can be set to.
func (s *Server) handleMeterTypes(w http.ResponseWriter, r *http.Request) {
	var req meterReq
	_ = decode(r, &req)
	hint := s.cfg.Spotread.Path
	if req.Path != "" {
		if !isLocal(r) {
			fail(w, http.StatusForbidden, errLocalOnly)
			return
		}
		hint = req.Path
	}
	// A calibration keeps the meter open, and only one program can have it.
	s.mu.Lock()
	open := s.sess != nil
	s.mu.Unlock()
	if open || s.profilingNow() != nil {
		fail(w, http.StatusConflict, errors.New("the meter is in use by a calibration"))
		return
	}
	s.readMu.Lock()
	defer s.readMu.Unlock()
	t, err := meter.ListTypes(r.Context(), hint)
	if err != nil {
		fail(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, t)
}

// handleCorrection keeps a copy of a correction file picked in the browser.
// The body is the file, and its name is in the address.
func (s *Server) handleCorrection(w http.ResponseWriter, r *http.Request) {
	if !isLocal(r) {
		fail(w, http.StatusForbidden, errLocalOnly)
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 8<<20))
	if err != nil {
		fail(w, http.StatusBadRequest, errors.New("that file is too big to be a correction file"))
		return
	}
	c, err := meter.SaveCorrection(filepath.Join(s.cfg.SessionDir, "corrections"), r.URL.Query().Get("name"), data)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, c)
}
