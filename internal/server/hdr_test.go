package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
	"time"

	"github.com/danvanton/easy-calibrate/internal/hdr"
)

func hdrWait(t *testing.T, h http.Handler, want hdr.Phase) *hdr.State {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if st := state(t, h).HDR; st != nil && st.Run != nil && st.Run.Phase == want {
			return st.Run
		}
	}
	t.Fatalf("never got to %q: %+v", want, state(t, h).HDR.Run)
	return nil
}

func TestHDRMonitor(t *testing.T) { testProfiling(t, false) }
func TestSDRMonitor(t *testing.T) { testProfiling(t, true) }

func testProfiling(t *testing.T, sdr bool) {
	h := New(Config{SessionDir: t.TempDir(), SimDelay: time.Nanosecond}, fstest.MapFS{}).Handler()
	step := func(name string, body map[string]any, code int) {
		t.Helper()
		body["demo"], body["sdr"] = true, sdr
		if w := post(t, h, "/api/hdr/"+name, body); w.Code != code {
			t.Fatalf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	step("measure", map[string]any{}, 409) // nothing begun
	step("begin", map[string]any{"display": "nope"}, 409)
	step("begin", map[string]any{"display": "demo", "options": map[string]any{"gamma": "2.2"}}, 200)
	if w := post(t, h, "/api/hdr/begin", map[string]any{"demo": true, "sdr": !sdr, "display": "demo", "options": map[string]any{"gamma": "2.2"}}); w.Code != 409 {
		t.Errorf("two at once: %d", w.Code)
	}
	hdrWait(t, h, hdr.Placing)
	step("measure", map[string]any{}, 200)
	st := hdrWait(t, h, hdr.Review)
	if st.BeforeScore == nil || len(st.BeforeResult) == 0 || len(st.Before) != 0 {
		t.Errorf("nothing to show: %+v", st)
	}
	step("apply", map[string]any{"options": map[string]any{"colors": true, "curve": true}}, 200)
	if st = hdrWait(t, h, hdr.Done); st.AfterScore.Total() > st.BeforeScore.Total()/3 {
		t.Errorf("after: %+v", st.AfterScore)
	}
	step("trim", map[string]any{"options": map[string]any{"trim": []float64{0, 0, 40}}}, 200)
	for st = hdrWait(t, h, hdr.Done); st.Error == ""; st = hdrWait(t, h, hdr.Done) {
		time.Sleep(time.Millisecond) // refused, once it was looked at
	}
	step("compare", map[string]any{"display": "nope", "before": true}, 409)
	step("compare", map[string]any{"display": "demo", "before": true}, 200)
	step("compare", map[string]any{"display": "demo"}, 200)
	step("undo", map[string]any{"display": "demo"}, 200)
	if got := state(t, h).HDR; got.Run != nil {
		t.Errorf("still going: %+v", got.Run)
	}
	step("nonsense", map[string]any{}, 404)
}

// Only the computer itself may change its color profiles.
func TestHDROnlyLocally(t *testing.T) {
	h := New(Config{SessionDir: t.TempDir()}, fstest.MapFS{}).Handler()
	for _, r := range []*http.Request{httptest.NewRequest("POST", "/api/hdr/undo", nil), httptest.NewRequest("GET", "/api/hdr/displays", nil)} {
		r.Host, r.RemoteAddr = "192.168.1.5:8642", "192.168.1.20:1234"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusForbidden {
			t.Errorf("%s: %d", r.URL, w.Code)
		}
	}
}

// The steps before measuring, over the same address the page uses.
func TestHDRGuided(t *testing.T) {
	h := New(Config{SessionDir: t.TempDir(), SimDelay: time.Nanosecond}, fstest.MapFS{}).Handler()
	step := func(name string, body map[string]any, code int) {
		t.Helper()
		body["demo"] = true
		if w := post(t, h, "/api/hdr/"+name, body); w.Code != code {
			t.Fatalf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	step("begin", map[string]any{"display": "demo", "guide": true}, 200)
	if hdrWait(t, h, hdr.Placing).Guide == nil {
		t.Fatal("the steps weren't offered")
	}
	step("guide", map[string]any{}, 200)
	hdrWait(t, h, hdr.Modes)
	step("mode", map[string]any{"name": " "}, 409)
	step("mode", map[string]any{"name": "HDR_Movie"}, 200)
	if g := hdrWait(t, h, hdr.Modes).Guide; len(g.Modes) != 1 || g.Modes[0].Readings != nil || !g.Modes[0].Best {
		t.Errorf("after one mode: %+v", g)
	}
	step("use-mode", map[string]any{"name": "HDR_Movie"}, 200)
	step("open", map[string]any{"open": []string{"volume"}}, 409)
	step("open", map[string]any{"open": []string{"contrast", "dimming"}}, 200)
	step("next", map[string]any{"at": 1}, 409)
	step("next", map[string]any{"at": 0}, 200)
	step("tune", map[string]any{"at": 1, "values": map[string]any{"Contrast": 50}, "top": 100}, 200)
	hdrWait(t, h, hdr.Tuning)
	step("settle", map[string]any{"at": 1}, 200)
	step("next", map[string]any{"at": 1}, 200)
	if g := hdrWait(t, h, hdr.Placing).Guide; !g.Done || len(g.Kept) != 2 {
		t.Errorf("at the end: %+v", g)
	}
	step("back", map[string]any{}, 200)
	step("close", map[string]any{}, 200)
	if got := state(t, h).HDR; got.Run != nil {
		t.Errorf("still going: %+v", got.Run)
	}
}
