package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
	"time"
)

func getJSON(t *testing.T, h http.Handler, path string, v any) int {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "http://127.0.0.1:8642"+path, nil))
	if w.Code == 200 {
		if err := json.Unmarshal(w.Body.Bytes(), v); err != nil {
			t.Fatal(err)
		}
	}
	return w.Code
}

func TestResults(t *testing.T) {
	dir := t.TempDir()
	cfg := Config{SessionDir: dir, SimDelay: time.Millisecond}
	h := New(cfg, fstest.MapFS{}).Handler()
	var list []PastResult
	if getJSON(t, h, "/api/results", &list); list == nil || len(list) != 0 {
		t.Fatalf("at first: %+v", list)
	}

	// A file as an older version wrote it: no version, guide or sdr in it.
	const old = `{"phase":"done","id":"20200102-030405","display":{"key":"k","name":"AORUS FV43U"},"meter":"Spyder5","options":{"curve":true,"colors":true,"trim":[0,0,0]},
		"profile":"Easy Calibrate HDR x.icm","newPeak":677,"before":[{}],"notes":["a note"],
		"beforeScore":{"grayAvg":4.4,"peak":763},"afterScore":{"grayAvg":1,"peak":680},"beforeResult":[{"name":"50% gray","level":50}],"afterResult":[{"name":"50% gray","level":50}]}`
	if err := os.MkdirAll(filepath.Join(dir, "hdr"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"hdr/20200102-030405.json": old, "hdr/undo.json": `{"k":{"name":"AORUS FV43U","current":"Easy Calibrate HDR x.icm"}}`, "20200101-000000.json": "{"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	h = New(cfg, fstest.MapFS{}).Handler()
	okPost(t, h, "/api/session", map[string]any{"setup": map[string]any{"tv": "Hisense 55U8H", "format": "hdr10", "beforeSweep": true}, "meter": map[string]any{"kind": "sim"}})
	for i := 0; i < 30 && state(t, h).Step.Kind == "read"; i++ {
		okPost(t, h, "/api/read", nil)
	}
	if getJSON(t, h, "/api/results", &list); len(list) != 1 {
		t.Fatalf("the open session has its own page: %+v", list)
	}
	okPost(t, h, "/api/session/close", nil)
	if getJSON(t, h, "/api/results", &list); len(list) != 2 {
		t.Fatalf("%d results", len(list))
	}
	tv, run := list[0], list[1]
	if tv.Session == nil || tv.Session.Done || tv.Session.Report.Before == nil || tv.Session.Report.Rows != nil {
		t.Errorf("the session, newest first and only its scores: %+v", tv)
	}
	if run.Run == nil || run.ID != "hdr-20200102-030405" || !run.InUse || run.Run.BeforeResult != nil {
		t.Errorf("the monitor: %+v", run)
	}

	var one PastResult
	if code := getJSON(t, h, "/api/results/"+run.ID, &one); code != 200 || len(one.Run.AfterResult) != 1 || one.Run.NewPeak != 677 || len(one.Run.Notes) != 1 || !one.InUse {
		t.Errorf("%d %+v", code, one.Run)
	}
	one = PastResult{}
	if code := getJSON(t, h, "/api/results/"+tv.ID, &one); code != 200 || len(one.Session.Report.Rows) == 0 {
		t.Errorf("%d %+v", code, one.Session)
	}
	for _, id := range []string{"hdr-undo", "sdr-20200102-030405", "session-..%2Fx", "nonsense", "session-20200101-000001"} {
		if code := getJSON(t, h, "/api/results/"+id, &one); code != 404 {
			t.Errorf("%s: %d", id, code)
		}
	}
}
