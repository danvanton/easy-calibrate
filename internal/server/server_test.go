package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
	"time"

	"github.com/danvanton/easy-calibrate/internal/guide"
	"github.com/danvanton/easy-calibrate/internal/session"
)

func post(t *testing.T, h http.Handler, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	b, _ := json.Marshal(body)
	req := httptest.NewRequest("POST", "http://127.0.0.1:8642"+path, bytes.NewReader(b))
	req.RemoteAddr = "127.0.0.1:5000"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func state(t *testing.T, h http.Handler) stateResp {
	t.Helper()
	req := httptest.NewRequest("GET", "http://127.0.0.1:8642/api/state", nil)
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
	h := New(Config{SessionDir: dir, Version: "test", SimDelay: time.Millisecond}, fstest.MapFS{}).Handler()
	if w := post(t, h, "/api/session", map[string]any{
		"setup": map[string]any{"tv": "Hisense 55U8H", "format": "sdr", "beforeSweep": true, "brightness": true, "color": true},
		"meter": map[string]any{"kind": "sim"},
	}); w.Code != 200 {
		t.Fatalf("new session: %d %s", w.Code, w.Body)
	}
	for i := 0; i < 300; i++ {
		st := state(t, h)
		switch st.Step.Kind {
		case "choose":
			if w := post(t, h, "/api/fine", map[string]any{"points": 10}); w.Code != 200 {
				t.Fatalf("fine: %d %s", w.Code, w.Body)
			}
		case "done":
			rep := BuildReport(finishedSession(t, dir))
			if rep.After == nil || rep.Before == nil || rep.After.AvgDE >= rep.Before.AvgDE {
				t.Fatalf("report did not improve: %+v %+v", rep.Before, rep.After)
			}
			if rep.ColorAfter == nil || rep.ColorAfter.Count != 6 || rep.ColorBefore == nil || rep.ColorAfter.AvgDE >= rep.ColorBefore.AvgDE {
				t.Fatalf("colors did not improve: %+v %+v", rep.ColorBefore, rep.ColorAfter)
			}
			return
		case "read":
			if w := post(t, h, "/api/read", map[string]any{"level": st.Step.Patch.Level, "color": st.Step.Patch.Color}); w.Code != 200 {
				t.Fatalf("read: %d %s", w.Code, w.Body)
			}
		case "adjust":
			var changes []map[string]any
			for _, sg := range st.Step.Changes {
				changes = append(changes, map[string]any{"control": sg.Control, "value": sg.To})
			}
			if w := post(t, h, "/api/adjust", map[string]any{"changes": changes}); w.Code != 200 {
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
	req := httptest.NewRequest("POST", "http://192.168.1.10:8642/api/meter/test", bytes.NewReader(b))
	req.RemoteAddr = "192.168.1.20:5000"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("remote spotread path should be refused, got %d", w.Code)
	}
}

func TestCrossSiteRefused(t *testing.T) {
	h := New(Config{SessionDir: t.TempDir()}, fstest.MapFS{}).Handler()
	req := httptest.NewRequest("POST", "http://127.0.0.1:8642/api/session/close", nil)
	req.RemoteAddr = "127.0.0.1:5000"
	req.Header.Set("Origin", "https://evil.example")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("got %d", w.Code)
	}
}

func TestRebindingHostRefused(t *testing.T) {
	h := New(Config{SessionDir: t.TempDir()}, fstest.MapFS{}).Handler()
	for host, want := range map[string]int{
		"evil.example:8642": http.StatusForbidden,
		"localhost:8642":    http.StatusOK,
		"127.0.0.1:8642":    http.StatusOK,
		"[::1]:8642":        http.StatusOK,
		"192.168.1.10:8642": http.StatusOK,
	} {
		req := httptest.NewRequest("GET", "/api/state", nil)
		req.Host = host
		req.RemoteAddr = "127.0.0.1:5000"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != want {
			t.Errorf("Host %s: got %d, want %d", host, w.Code, want)
		}
	}
}

func TestStateDoesNotWrite(t *testing.T) {
	dir := t.TempDir()
	h := New(Config{SessionDir: dir}, fstest.MapFS{}).Handler()
	if w := post(t, h, "/api/session", map[string]any{"setup": map[string]any{"format": "sdr"}, "meter": map[string]any{"kind": "sim"}}); w.Code != 200 {
		t.Fatalf("new session: %d %s", w.Code, w.Body)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	before, _ := os.ReadFile(files[0])
	time.Sleep(10 * time.Millisecond)
	for i := 0; i < 3; i++ {
		state(t, h)
	}
	after, _ := os.ReadFile(files[0])
	if !bytes.Equal(before, after) {
		t.Fatal("GET /api/state changed the session file")
	}
}

// A reading that finishes after a new session was started must not land in
// the new session, even though both are on the same phase and round.
func TestReadingDoesNotCrossSessions(t *testing.T) {
	dir := t.TempDir()
	h := New(Config{SessionDir: dir}, fstest.MapFS{}).Handler()
	newSess := func() {
		if w := post(t, h, "/api/session", map[string]any{"setup": map[string]any{"format": "sdr"}, "meter": map[string]any{"kind": "sim"}}); w.Code != 200 {
			t.Fatalf("new session: %d %s", w.Code, w.Body)
		}
	}
	newSess()
	done := make(chan int)
	go func() { done <- post(t, h, "/api/read", map[string]any{}).Code }()
	time.Sleep(100 * time.Millisecond) // the sim meter takes 400 ms
	newSess()
	if code := <-done; code != http.StatusConflict {
		t.Fatalf("stale reading: got %d, want 409", code)
	}
	if st := state(t, h); len(st.Session.Readings) != 0 {
		t.Fatalf("new session has %d readings", len(st.Session.Readings))
	}
}

func TestQuitOnlyFromThisComputer(t *testing.T) {
	quits := 0
	h := New(Config{SessionDir: t.TempDir(), Quit: func() { quits++ }}, fstest.MapFS{}).Handler()
	req := httptest.NewRequest("POST", "http://192.168.1.10:8642/api/quit", nil)
	req.RemoteAddr = "192.168.1.20:5000"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden || quits != 0 {
		t.Fatalf("remote quit: %d, quits %d", w.Code, quits)
	}
	if w := post(t, h, "/api/quit", nil); w.Code != http.StatusOK || quits != 1 {
		t.Fatalf("local quit: %d, quits %d", w.Code, quits)
	}
}

func TestRunningRecognizesOnlyThisApp(t *testing.T) {
	ours := httptest.NewServer(New(Config{SessionDir: t.TempDir()}, fstest.MapFS{}).Handler())
	defer ours.Close()
	other := httptest.NewServer(http.NotFoundHandler())
	defer other.Close()
	if !Running(ours.Listener.Addr().String()) {
		t.Error("did not recognize Easy Calibrate")
	}
	if Running(other.Listener.Addr().String()) {
		t.Error("took another program for Easy Calibrate")
	}
}

func TestMeterSetupOnlyFromThisComputer(t *testing.T) {
	h := New(Config{SessionDir: t.TempDir()}, fstest.MapFS{}).Handler()
	for _, path := range []string{"/api/meter/driver", "/api/meter/vendor-data"} {
		req := httptest.NewRequest("POST", "http://192.168.1.10:8642"+path, bytes.NewReader([]byte(`{"path":"/bin/sh"}`)))
		req.RemoteAddr = "192.168.1.20:5000"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Errorf("%s from another device: got %d", path, w.Code)
		}
	}
}

func TestRedo(t *testing.T) {
	dir := t.TempDir()
	h := New(Config{SessionDir: dir, SimDelay: time.Millisecond}, fstest.MapFS{}).Handler()
	if w := post(t, h, "/api/session", map[string]any{"setup": map[string]any{"format": "hdr10", "beforeSweep": true}, "meter": map[string]any{"kind": "sim"}}); w.Code != 200 {
		t.Fatalf("new session: %d %s", w.Code, w.Body)
	}
	for i := 0; i < 3; i++ {
		if w := post(t, h, "/api/read", nil); w.Code != 200 {
			t.Fatalf("read: %d %s", w.Code, w.Body)
		}
	}
	if w := post(t, h, "/api/redo", map[string]any{"id": 2}); w.Code != 200 {
		t.Fatalf("redo: %d %s", w.Code, w.Body)
	}
	// Saved, so it holds after a restart too; and a repeated tap does nothing.
	h = reopened(t, Config{SessionDir: dir, SimDelay: time.Millisecond})
	if w := post(t, h, "/api/redo", map[string]any{"id": 2}); w.Code != http.StatusConflict {
		t.Fatalf("second redo of the same reading: %d", w.Code)
	}
	st := state(t, h)
	if st.Step.Patch.Level != 0 || len(st.Session.Readings) != 2 || len(st.Redo) != 2 {
		t.Fatalf("after redo: %+v, %d readings, redo %v", st.Step, len(st.Session.Readings), st.Redo)
	}
}

// reopened is the app after a restart, with its unfinished session continued.
func reopened(t *testing.T, cfg Config) http.Handler {
	t.Helper()
	h := New(cfg, fstest.MapFS{}).Handler()
	u := state(t, h).Unfinished
	if u == nil {
		return h // finished
	}
	if w := post(t, h, "/api/session/"+u.ID+"/resume", nil); w.Code != 200 {
		t.Fatalf("resume: %d %s", w.Code, w.Body)
	}
	return h
}

func TestUnfinishedSession(t *testing.T) {
	cfg := Config{SessionDir: t.TempDir(), SimDelay: time.Nanosecond}
	open := func() http.Handler { return New(cfg, fstest.MapFS{}).Handler() }
	begin := func(h http.Handler) string {
		t.Helper()
		if w := post(t, h, "/api/session", map[string]any{"setup": map[string]any{"tv": "Hisense 55U8H", "format": "sdr", "beforeSweep": true}, "meter": map[string]any{"kind": "sim"}}); w.Code != 200 {
			t.Fatalf("new session: %d %s", w.Code, w.Body)
		}
		if w := post(t, h, "/api/read", nil); w.Code != 200 {
			t.Fatalf("read: %d %s", w.Code, w.Body)
		}
		return state(t, h).Session.ID
	}
	saved := func(id string) *session.Session {
		t.Helper()
		s, err := session.Load(filepath.Join(cfg.SessionDir, id+".json"))
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	h := open()
	if st := state(t, h); st.Unfinished != nil {
		t.Fatalf("at first: %+v", st.Unfinished)
	}
	id := begin(h)
	last := saved(id).Updated

	// The next time, the app asks, and asking changes nothing.
	h = open()
	st := state(t, h)
	if u := st.Unfinished; st.Session != nil || u == nil || u.ID != id || u.Setup.TV != "Hisense 55U8H" || u.Title == "" || !u.Updated.Equal(last) || !saved(id).Updated.Equal(last) {
		t.Fatalf("%+v, session %v", u, st.Session)
	}
	if w := post(t, h, "/api/session/other/resume", nil); w.Code != http.StatusConflict {
		t.Errorf("another one: %d", w.Code)
	}
	if w := post(t, h, "/api/session/"+id+"/resume", nil); w.Code != 200 {
		t.Fatalf("resume: %d %s", w.Code, w.Body)
	}
	if st := state(t, h); st.Session == nil || st.Session.ID != id || len(st.Session.Readings) != 1 || st.Unfinished != nil {
		t.Fatalf("continued: %+v", st)
	}

	// Put away, it isn't asked about again, and its readings stay.
	h = open()
	if w := post(t, h, "/api/session/"+id+"/end", nil); w.Code != 200 {
		t.Fatalf("end: %d %s", w.Code, w.Body)
	}
	for _, h := range []http.Handler{h, open()} {
		if st := state(t, h); st.Session != nil || st.Unfinished != nil {
			t.Fatalf("put away, but %+v", st)
		}
	}
	if n := len(saved(id).Readings); n != 1 {
		t.Errorf("%d readings left", n)
	}

	// The same after "End this session", and for one that a new one replaces.
	h = open()
	begin(h)
	post(t, h, "/api/session/close", nil)
	if st := state(t, open()); st.Unfinished != nil {
		t.Errorf("ended, but %+v", st.Unfinished)
	}
	old := begin(open())
	h = open()
	if newer := begin(h); newer == old || !saved(old).Ended || state(t, h).Session.ID != newer {
		t.Errorf("replaced by %s: %+v", newer, saved(old).Ended)
	}
}
