package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
	"time"

	"github.com/danvanton/easy-calibrate/internal/guide"
	"github.com/danvanton/easy-calibrate/internal/session"
)

type profileList struct {
	Profiles []*Profile     `json:"profiles"`
	Session  *session.Setup `json:"session"`
	ID       string         `json:"sessionId"`
	Open     bool           `json:"open"`
}

func profiles(t *testing.T, h http.Handler) profileList {
	t.Helper()
	req := httptest.NewRequest("GET", "http://127.0.0.1:8642/api/profiles", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	var l profileList
	if err := json.Unmarshal(w.Body.Bytes(), &l); err != nil {
		t.Fatal(err)
	}
	return l
}

func okPost(t *testing.T, h http.Handler, path string, body any) []byte {
	t.Helper()
	w := post(t, h, path, body)
	if w.Code != 200 {
		t.Fatalf("%s: %d %s", path, w.Code, w.Body)
	}
	return w.Body.Bytes()
}

func TestProfileFromSession(t *testing.T) {
	dir := t.TempDir()
	cfg := Config{SessionDir: dir, SimDelay: time.Millisecond}
	h := New(cfg, fstest.MapFS{}).Handler()
	okPost(t, h, "/api/session", map[string]any{
		"setup": map[string]any{"tv": "Hisense 55U8H", "pictureMode": "FILMMAKER MODE", "format": "hdr10",
			"settings": map[string]string{"Brightness": "50", "Contrast": "50", "Backlight": ""}},
		"meter": map[string]any{"kind": "sim"},
	})
	for i := 0; ; i++ {
		st := state(t, h).Step
		if st.Kind == "done" {
			break
		}
		if i > 100 {
			t.Fatal("session did not finish")
		}
		switch {
		case st.Kind == "choose":
			okPost(t, h, "/api/fine", map[string]any{"points": 0})
		case st.Kind == "adjust":
			okPost(t, h, "/api/adjust", map[string]any{"control": st.Suggestion.Control, "value": st.Suggestion.To})
		default:
			okPost(t, h, "/api/read", nil)
		}
	}
	// Changed after the final sweep, as in the first real session.
	okPost(t, h, "/api/adjust", map[string]any{"control": "Red Offset", "value": 3})
	okPost(t, h, "/api/adjust", map[string]any{"control": "brightness", "value": 47})
	okPost(t, h, "/api/session/close", nil)

	// The session can still be saved after it was ended, and after a restart.
	h = New(cfg, fstest.MapFS{}).Handler()
	l := profiles(t, h)
	if l.Open || l.Session == nil || len(l.Profiles) != 0 {
		t.Fatalf("%+v", l)
	}
	if w := post(t, h, "/api/profiles", map[string]any{"sessionId": l.ID, "name": " "}); w.Code != http.StatusBadRequest {
		t.Fatalf("no name: %d", w.Code)
	}
	okPost(t, h, "/api/profiles", map[string]any{"sessionId": l.ID, "name": "Movies"})
	p := profiles(t, h).Profiles[0]
	su := p.Setup
	if p.Name != "Movies" || p.SessionID != l.ID || su.Settings["Brightness"] != "47" || su.Settings["Contrast"] != "50" || su.Controls["Red Offset"] != 3 {
		t.Fatalf("settings: %+v", p)
	}
	if _, ok := su.Settings["Backlight"]; ok || len(su.Controls) != 6 {
		t.Fatalf("blank and repeated settings should be gone: %+v", su)
	}
	res := p.Results
	if res == nil || res.Report.After == nil || res.Settings["Brightness"] != "50" || res.Controls["Red Offset"] == 3 {
		t.Fatalf("results should be for the measured settings: %+v", res)
	}
	if s, _ := session.Latest(dir); s == nil || s.ID != l.ID || s.Phase != guide.PhaseDone {
		t.Fatal("the profile was taken for a session")
	}

	// Correct it by hand. The results and signal type stay.
	okPost(t, h, "/api/profiles/"+p.ID, map[string]any{"name": "Movies, dark room", "tv": su.TV, "format": "sdr",
		"settings": map[string]string{"Brightness": "46"}, "controls": map[string]float64{"Green Gain": -8}})
	p = profiles(t, h).Profiles[0]
	if p.Name != "Movies, dark room" || p.Setup.Settings["Brightness"] != "46" || p.Setup.Controls["Green Gain"] != -8 ||
		p.Setup.Format != "hdr10" || p.Results == nil || p.Results.Settings["Brightness"] != "50" {
		t.Fatalf("edited: %+v", p)
	}
	okPost(t, h, "/api/profiles/"+p.ID+"/delete", nil)
	if n := len(profiles(t, h).Profiles); n != 0 {
		t.Fatalf("%d left after deleting", n)
	}
}

func TestProfileByHand(t *testing.T) {
	h := New(Config{SessionDir: t.TempDir()}, fstest.MapFS{}).Handler()
	body := map[string]any{"profile": map[string]any{"name": "HDR", "format": "hdr10", "controls": map[string]float64{"Blue Gain": -14}}}
	okPost(t, h, "/api/profiles", body)
	okPost(t, h, "/api/profiles", body) // the same second
	l := profiles(t, h)
	if len(l.Profiles) != 2 || l.Profiles[0].Results != nil || l.Profiles[0].Setup.Controls["Blue Gain"] != -14 || l.Session != nil {
		t.Fatalf("%+v", l)
	}
}

func TestProfileIDStaysInFolder(t *testing.T) {
	h := New(Config{SessionDir: t.TempDir()}, fstest.MapFS{}).Handler()
	for _, id := range []string{"..%2Fsecret", "20261231-000000", "x"} {
		if w := post(t, h, "/api/profiles/"+id+"/delete", nil); w.Code != http.StatusNotFound {
			t.Errorf("%s: %d", id, w.Code)
		}
	}
}
