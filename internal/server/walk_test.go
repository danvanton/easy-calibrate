package server

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"net/http/httptest"
	"os"
	"runtime/debug"
	"testing"
	"testing/fstest"
	"time"

	"github.com/danvanton/easy-calibrate/internal/guide"
	"github.com/danvanton/easy-calibrate/internal/meter"
	"github.com/danvanton/easy-calibrate/internal/session"
)

// Random walks through whole sessions: whatever is pressed, in any order, the
// app must keep answering and the saved session must load again. Only the first
// few walks save to disk, to keep this quick.
func TestRandomWalk(t *testing.T) {
	for seed := int64(0); seed < 25; seed++ {
		walk(t, seed)
	}
}

func walk(t *testing.T, seed int64) {
	rng := rand.New(rand.NewSource(seed))
	dir := ""
	if seed < 3 {
		dir = t.TempDir()
	}
	// Any file that exists: otherwise every request searches the whole PATH for
	// the tools, which takes minutes on Windows.
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cfg := Config{SessionDir: dir, SimDelay: time.Nanosecond, FFmpeg: self, Spotread: meter.SpotreadConfig{Path: self}}
	srv := New(cfg, fstest.MapFS{})
	h := srv.Handler()
	var trace []string
	defer func() {
		if r := recover(); r != nil {
			n := max(0, len(trace)-14)
			t.Errorf("seed %d: panic: %v\n%v\n%s", seed, r, trace[n:], debug.Stack())
		}
	}()
	do := func(path string, body any) int {
		b, _ := json.Marshal(body)
		trace = append(trace, fmt.Sprintf("%s %s", path, b))
		return post(t, h, path, body).Code
	}
	format := []string{"hdr10", "sdr"}[rng.Intn(2)]
	monitor := rng.Intn(3) == 0
	if monitor {
		format = "sdr"
	}
	do("/api/session", map[string]any{"setup": map[string]any{"tv": "Hisense 55U8H", "monitor": monitor, "format": format, "brightness": rng.Intn(4) > 0,
		"guided": rng.Intn(2) == 0, "beforeSweep": rng.Intn(3) == 0, "color": rng.Intn(3) == 0, "videos": rng.Intn(2) == 0}, "meter": map[string]any{"kind": "sim"}})
	// Clips, and Setup left Brightness and Contrast empty.
	srv.simTV.PointScale = []float64{0, 0.75}[rng.Intn(2)]
	srv.simTV.Contrast += float64(rng.Intn(25))
	srv.simTV.Ceil[0] = []float64{0, srv.simTV.Peak * 0.5}[rng.Intn(2)]
	srv.simTV.Gammas = map[string]float64{"": 1.6 + rng.Float64(), "1.8": 1.8, "2.0": 2, "2.2": 2.1, "2.4": 2.2 + 0.2*rng.Float64()}
	if rng.Intn(2) == 0 {
		delete(srv.sess.Controls, session.Brightness)
		delete(srv.sess.Controls, session.Contrast)
	}
	free := []string{"Brightness", "Contrast", "Backlight", "gamma", "Red Gain", "Blue Offset", "Red 90%"}
	for i := 0; i < 220; i++ {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "http://127.0.0.1/api/state", nil))
		var st stateResp
		if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil {
			t.Errorf("seed %d: state: %v %v", seed, err, trace[max(0, len(trace)-8):])
			return
		}
		switch x := rng.Float64(); {
		case x < 0.07 && len(st.Redo) > 0:
			do("/api/redo", map[string]any{"id": st.Redo[rng.Intn(len(st.Redo))]})
			continue
		case x < 0.11:
			do("/api/adjust", map[string]any{"control": free[rng.Intn(len(free))], "value": 30 + rng.Intn(20), "correction": rng.Intn(2) == 0})
			continue
		case x < 0.12:
			do("/api/skip", map[string]any{"phase": st.Step.Phase, "all": rng.Intn(2) == 0})
			continue
		case x < 0.13 && dir != "":
			srv.Close()
			h = New(cfg, fstest.MapFS{}).Handler()
			if st.Step.Kind == "done" {
				return
			}
			continue
		}
		if st.Step.Video != nil && rng.Intn(8) > 0 {
			do("/api/video/start", nil)
			if rng.Intn(4) == 0 {
				do([]string{"/api/video/stop", "/api/read", "/api/skip"}[rng.Intn(3)], map[string]any{"phase": st.Step.Phase})
			}
			if v := waitVideo(t, h).Video; v != nil && v.Error != "" {
				trace = append(trace, v.Error)
			}
			continue
		}
		switch st.Step.Kind {
		case "video":
			do("/api/skip", map[string]any{"phase": st.Step.Phase})
		case "prep":
			a := st.Step.Prep.Actions[rng.Intn(len(st.Step.Prep.Actions))].ID
			if y := rng.Float64(); y < 0.1 {
				a = "back"
			} else if y < 0.11 {
				a = "leave"
			}
			vs := map[string]float64{}
			for _, n := range st.Step.Prep.Numbers {
				vs[n] = float64(rng.Intn(50))
			}
			do("/api/prep", map[string]any{"phase": st.Step.Phase, "action": a, "value": []string{"1.8", "2.0", "2.2", "2.4", "Warm1", ""}[rng.Intn(6)], "values": vs})
		case "read":
			do("/api/read", map[string]any{"level": st.Step.Patch.Level, "color": st.Step.Patch.Color})
		case "adjust":
			var cs []change
			for _, c := range st.Step.Changes {
				cs = append(cs, change{Control: c.Control, Value: c.To})
			}
			do("/api/adjust", map[string]any{"changes": cs})
		case "pick":
			do("/api/adjust", map[string]any{"changes": []change{{Control: "Gamma", Choice: []string{"1.8", "2.0", "2.2", "2.4", ""}[rng.Intn(5)]}}})
		case "enter":
			do("/api/adjust", map[string]any{"changes": []change{{Control: st.Step.Controls[0], Value: 50}}, "correction": true})
		case "choose":
			if st.Step.Phase == guide.PhaseFindAsk {
				do("/api/finder", map[string]any{"run": rng.Intn(4) > 0})
				continue
			}
			do("/api/fine", map[string]any{"points": []int{0, 10}[rng.Intn(2)]})
		case "done":
			return
		}
	}
}
