package server

import (
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

// A whole monitor session over the API, read the way the pattern page does.
func TestMonitorSession(t *testing.T) {
	h := New(Config{SessionDir: t.TempDir(), SimDelay: time.Nanosecond}, fstest.MapFS{}).Handler()
	start := map[string]any{"setup": map[string]any{"monitor": true, "tv": "AORUS FV43U", "color": true, "brightness": true, "beforeSweep": true,
		"settings": map[string]string{"Gamma": "2.2"}}, "meter": map[string]any{"kind": "sim"}}
	if w := post(t, h, "/api/session", start); w.Code != 200 {
		t.Fatal(w.Body)
	}
	if w := post(t, h, "/api/read", nil); w.Code != http.StatusConflict {
		t.Errorf("a reading without saying what is on screen: %d", w.Code)
	}
	tvWords := regexp.MustCompile(`\bTVs?\b|Play |press Read|USB|Offset|Gain|Backlight|\.mp4|“[^”]*$`)
	check := func(text string) {
		if tvWords.MatchString(text) {
			t.Errorf("written for a TV: %q", text)
		}
	}
	phases := map[string]bool{}
	for i := 0; ; i++ {
		if i > 300 {
			t.Fatal("never finished")
		}
		st := state(t, h)
		step := st.Step
		phases[strings.SplitN(step.Phase, ":", 2)[0]] = true
		texts := []string{step.Title, step.Message, step.Find, st.Note}
		for _, c := range step.Changes {
			texts = append(texts, c.Text, c.Why)
			if c.Choice == "" && (c.To < -50 || c.To > 100) {
				t.Errorf("%s is out of the monitor's range", c.Text)
			}
			if step.Where == nil || step.Where.Pick[c.Control] == "" {
				t.Errorf("no directions for %s", c.Control)
			}
		}
		for _, v := range st.StopText {
			texts = append(texts, v)
		}
		for _, text := range texts {
			check(text)
		}
		switch step.Kind {
		case "read":
			p := step.Patch
			if p.RGB == nil || math.Abs(float64(max(p.RGB[0], p.RGB[1], p.RGB[2]))/255-p.Signal) > 1e-9 {
				t.Fatalf("patch %+v", p)
			}
			if w := post(t, h, "/api/read", map[string]any{"level": p.Level, "color": p.Color}); w.Code != 200 {
				t.Fatal(w.Body)
			}
		case "pick":
			post(t, h, "/api/adjust", map[string]any{"changes": []change{{Control: "Gamma", Choice: "2.0"}}})
		case "adjust":
			var cs []change
			for _, c := range step.Changes {
				cs = append(cs, change{Control: c.Control, Value: c.To})
			}
			post(t, h, "/api/adjust", map[string]any{"changes": cs})
		case "done":
			for _, p := range []string{"offset", "brightness", "fine?", "best"} {
				if phases[p] {
					t.Errorf("monitors have no %s step", p)
				}
			}
			for _, p := range []string{"before", "gamma", "gain", "color", "sweep"} {
				if !phases[p] {
					t.Errorf("no %s step", p)
				}
			}
			rep := report(t, h)
			for _, text := range append(rep.Advice, rep.Notes...) {
				check(text)
			}
			if rep.After.Passed != rep.After.Count || rep.After.AvgDE > 1.5 || rep.ColorAfter.AvgDE >= rep.ColorBefore.AvgDE {
				t.Errorf("after %+v, colors %+v, before %+v", rep.After, rep.ColorAfter, rep.ColorBefore)
			}
			t.Logf("gray %+v to %+v, color %+v to %+v, end %v", *rep.Before, *rep.After, *rep.ColorBefore, *rep.ColorAfter, rep.End.Controls)
			return
		default:
			t.Fatalf("unexpected %s step %s", step.Kind, step.Phase)
		}
	}
}

func TestMonitorIsSDR(t *testing.T) {
	h := New(Config{SessionDir: t.TempDir()}, fstest.MapFS{}).Handler()
	if w := post(t, h, "/api/session", map[string]any{"setup": map[string]any{"monitor": true, "format": "hdr10"}, "meter": map[string]any{"kind": "sim"}}); w.Code != 400 {
		t.Errorf("HDR10 on a monitor: %d", w.Code)
	}
}

func report(t *testing.T, h http.Handler) (rep Report) {
	t.Helper()
	if err := json.Unmarshal(get(h, "/api/report"), &rep); err != nil {
		t.Fatal(err)
	}
	return rep
}

func get(h http.Handler, path string) []byte {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "http://127.0.0.1:8642"+path, nil))
	return w.Body.Bytes()
}
