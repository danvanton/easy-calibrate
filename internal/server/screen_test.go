package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/danvanton/easy-calibrate/internal/meter"
)

// The answer goes into the session, and the meter gets the setting.
func TestScreenTypeIsRecorded(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake spotread is a shell script")
	}
	dir := t.TempDir()
	sr := filepath.Join(dir, "spotread")
	script := "#!/bin/sh\necho \"$@\" >>" + sr + ".log\necho ' Result is XYZ: 95 100 108, Yxy: 100 0.31 0.32'\n"
	if err := os.WriteFile(sr, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := Config{SessionDir: filepath.Join(dir, "s"), Spotread: meter.SpotreadConfig{Path: sr}}
	h := New(cfg, fstest.MapFS{}).Handler()
	w := post(t, h, "/api/session", map[string]any{
		"setup": map[string]any{"format": "sdr", "beforeSweep": true},
		"meter": map[string]any{"kind": "spotread", "mode": "oneshot", "screen": "led", "displayType": "e", "typeName": "LCD, White LED Backlight"}})
	if w.Code != 200 {
		t.Fatalf("new session: %d %s", w.Code, w.Body)
	}
	su := state(t, h).Session.Setup
	if su.Screen != "led" || su.DisplayType != "e" || su.TypeName != "LCD, White LED Backlight" || !strings.Contains(su.Meter, "screen type: Ordinary LED") {
		t.Fatalf("recorded %+v", su)
	}
	h = New(cfg, fstest.MapFS{}).Handler() // resumed
	if w := post(t, h, "/api/read", nil); w.Code != 200 {
		t.Fatalf("read: %d %s", w.Code, w.Body)
	}
	if log, _ := os.ReadFile(sr + ".log"); !strings.Contains(string(log), "-y e") {
		t.Errorf("spotread was run with %s", log)
	}
	if w := post(t, h, "/api/meter/types", map[string]any{}); w.Code != http.StatusConflict {
		t.Errorf("list of types during a session: %d", w.Code)
	}
}

func TestCorrectionOnlyFromThisComputer(t *testing.T) {
	dir := t.TempDir()
	h := New(Config{SessionDir: dir}, fstest.MapFS{}).Handler()
	file := "CCSS\nDISPLAY \"AORUS FV43U\"\nBEGIN_DATA\nEND_DATA\n"
	send := func(from string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "http://127.0.0.1:8642/api/meter/correction?name=a.ccss", bytes.NewReader([]byte(file)))
		req.RemoteAddr = from
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	if w := send("192.168.1.20:5000"); w.Code != http.StatusForbidden {
		t.Errorf("from another device: %d", w.Code)
	}
	w := send("127.0.0.1:5000")
	var c meter.Correction
	if _ = json.Unmarshal(w.Body.Bytes(), &c); w.Code != 200 || c.Name != "AORUS FV43U" {
		t.Fatalf("got %d %s", w.Code, w.Body)
	}
	if _, err := os.Stat(c.Path); err != nil {
		t.Error(err)
	}
}
