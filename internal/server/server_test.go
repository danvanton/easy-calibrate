package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"github.com/danvanton/easy-calibrate/internal/guide"
	"github.com/danvanton/easy-calibrate/internal/session"
)

func post(t *testing.T, h http.Handler, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	b, _ := json.Marshal(body)
	req := httptest.NewRequest("POST", path, bytes.NewReader(b))
	req.RemoteAddr = "127.0.0.1:5000"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func state(t *testing.T, h http.Handler) stateResp {
	t.Helper()
	req := httptest.NewRequest("GET", "/api/state", nil)
	req.RemoteAddr = "127.0.0.1:5000"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	var st stateResp
	if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	return st
}

// TestDemoSessionEndToEnd walks a full demo session through the HTTP API.
func TestDemoSessionEndToEnd(t *testing.T) {
	dir := t.TempDir()
	h := New(Config{SessionDir: dir, Version: "test"}, fstest.MapFS{}).Handler()
	if w := post(t, h, "/api/session", map[string]any{
		"setup": map[string]any{"tv": "Hisense 55U8H", "format": "sdr", "beforeSweep": true},
		"meter": map[string]any{"kind": "sim"},
	}); w.Code != 200 {
		t.Fatalf("new session: %d %s", w.Code, w.Body)
	}
	for i := 0; i < 300; i++ {
		st := state(t, h)
		switch st.Step.Kind {
		case "done":
			rep := BuildReport(finishedSession(t, dir))
			if rep.After == nil || rep.Before == nil || rep.After.AvgDE >= rep.Before.AvgDE {
				t.Fatalf("report did not improve: %+v %+v", rep.Before, rep.After)
			}
			return
		case "read":
			if w := post(t, h, "/api/read", map[string]any{"level": st.Step.Patch.Level}); w.Code != 200 {
				t.Fatalf("read: %d %s", w.Code, w.Body)
			}
		case "adjust":
			sg := st.Step.Suggestion
			if w := post(t, h, "/api/adjust", map[string]any{"control": sg.Control, "value": sg.To, "suggested": true}); w.Code != 200 {
				t.Fatalf("adjust: %d %s", w.Code, w.Body)
			}
		}
	}
	t.Fatal("session did not finish")
}

func finishedSession(t *testing.T, dir string) *session.Session {
	t.Helper()
	sess, err := session.Latest(dir)
	if err != nil || sess == nil {
		t.Fatalf("load: %v", err)
	}
	if sess.Phase != guide.PhaseDone {
		t.Fatalf("phase %s", sess.Phase)
	}
	return sess
}

func TestRemoteCannotSetPrograms(t *testing.T) {
	h := New(Config{SessionDir: t.TempDir()}, fstest.MapFS{}).Handler()
	b, _ := json.Marshal(map[string]any{"kind": "spotread", "path": "/bin/sh"})
	req := httptest.NewRequest("POST", "/api/meter/test", bytes.NewReader(b))
	req.RemoteAddr = "192.168.1.20:5000"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("remote spotread path should be refused, got %d", w.Code)
	}
}

func TestCrossSiteRefused(t *testing.T) {
	h := New(Config{SessionDir: t.TempDir()}, fstest.MapFS{}).Handler()
	req := httptest.NewRequest("POST", "/api/session/close", nil)
	req.RemoteAddr = "127.0.0.1:5000"
	req.Header.Set("Origin", "https://evil.example")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("got %d", w.Code)
	}
}
