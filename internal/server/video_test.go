package server

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/danvanton/easy-calibrate/internal/follow"
	"github.com/danvanton/easy-calibrate/internal/guide"
	"github.com/danvanton/easy-calibrate/internal/patterns"
	"github.com/danvanton/easy-calibrate/internal/session"
)

func videoSession(t *testing.T, delay time.Duration) (*Server, http.Handler) {
	t.Helper()
	srv := New(Config{SessionDir: t.TempDir(), SimDelay: delay}, fstest.MapFS{})
	t.Cleanup(srv.Close)
	h := srv.Handler()
	if w := post(t, h, "/api/session", map[string]any{
		"setup": map[string]any{"format": "hdr10", "beforeSweep": true, "color": true, "videos": true},
		"meter": map[string]any{"kind": "sim"}}); w.Code != 200 {
		t.Fatal(w.Body)
	}
	return srv, h
}

// waitVideo waits for a video to end.
func waitVideo(t *testing.T, h http.Handler) stateResp {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(2 * time.Millisecond) {
		if st := state(t, h); st.Video == nil || !st.Video.Running {
			return st
		}
	}
	t.Fatal("the video never ended")
	return stateResp{}
}

func TestSweepFromOneVideo(t *testing.T) {
	_, h := videoSession(t, time.Nanosecond)
	st := state(t, h)
	if st.Step.Video == nil || st.Step.Video.Patterns != 18 || st.Step.Phase != guide.PhaseBefore {
		t.Fatalf("step %+v", st.Step)
	}
	if w := post(t, h, "/api/video/start", nil); w.Code != 200 {
		t.Fatal(w.Body)
	}
	st = waitVideo(t, h)
	if st.Video != nil {
		t.Fatal(st.Video.Error)
	}
	// What a slow reading missed is asked for on its own.
	missed := st.Session.Video.Missed
	if missed > 2 || len(st.Session.Readings) != 18-missed {
		t.Errorf("%d readings, %d missed", len(st.Session.Readings), missed)
	}
	if r := st.Session.Readings[0]; r.Level != 100 || r.Color != "" || r.Eval.Y < 500 {
		t.Errorf("first reading %+v", r)
	}
	if missed == 0 && st.Step.Phase == guide.PhaseBefore {
		t.Errorf("still at %+v", st.Step)
	}
	if len(st.Redo) == 0 {
		t.Error("nothing to redo")
	}
}

func TestStopVideo(t *testing.T) {
	srv, h := videoSession(t, 400*time.Millisecond) // slow enough to be caught at it
	if w := post(t, h, "/api/video/start", nil); w.Code != 200 {
		t.Fatal(w.Body)
	}
	for _, path := range []string{"/api/video/start", "/api/video/files", "/api/read", "/api/redo", "/api/skip", "/api/adjust", "/api/fine", "/api/meter/test"} {
		body := map[string]any{"kind": "sim"}
		if w := post(t, h, path, body); w.Code != 409 || !strings.Contains(w.Body.String(), "Press Stop") {
			t.Errorf("%s while the video plays: %d %s", path, w.Code, w.Body)
		}
	}
	for end := time.Now().Add(5 * time.Second); state(t, h).Video.Readings == 0 && time.Now().Before(end); {
		time.Sleep(5 * time.Millisecond)
	}
	if w := post(t, h, "/api/video/stop", nil); w.Code != 200 {
		t.Fatal(w.Body)
	}
	srv.readMu.Lock() // the reading has let go of the meter
	srv.readMu.Unlock()
	if kept, _ := filepath.Glob(filepath.Join(srv.cfg.SessionDir, "video", "*.json")); len(kept) != 1 {
		t.Errorf("readings kept after Stop: %q", kept)
	}
	st := state(t, h)
	if st.Video != nil || len(st.Session.Readings) != 0 || st.Step.Video == nil {
		t.Errorf("after Stop: %+v %+v", st.Video, st.Step)
	}
	// One file at a time instead, and back.
	post(t, h, "/api/video/files", nil)
	if st := state(t, h); st.Step.Video != nil || !st.Step.MayVideo || st.Step.Patch.Level != 100 {
		t.Errorf("separate files: %+v", st.Step)
	}
	if w := post(t, h, "/api/video/start", nil); w.Code != 409 {
		t.Errorf("started without a video: %d", w.Code)
	}
	post(t, h, "/api/video/use", nil)
	if st := state(t, h); st.Step.Video == nil {
		t.Error("the video didn't come back")
	}
	post(t, h, "/api/video/slow", nil)
	if st := state(t, h); !strings.Contains(st.Step.Video.File, "30 s each") {
		t.Errorf("slow video: %+v", st.Step.Video)
	}
	// A session that is closed meanwhile isn't written to.
	post(t, h, "/api/video/start", nil)
	post(t, h, "/api/session/close", nil)
	srv.readMu.Lock()
	srv.readMu.Unlock()
	if st := state(t, h); st.Session != nil || st.Video != nil {
		t.Errorf("after closing: %+v", st.Video)
	}
}

// Patterns the video missed are asked for one by one, in the usual order, and
// white that was missed still sets the scores.
func TestMissedPatterns(t *testing.T) {
	s := session.New(session.Setup{Format: patterns.HDR10, BeforeSweep: true, Videos: true}, "")
	st := guide.Next(s)
	v, ok := guide.VideoFor(s, st)
	if !ok || v.Patterns() != 11 {
		t.Fatal("no video")
	}
	tv := newSim(s.Setup)
	var res follow.Result
	for _, sl := range v.Slots[:v.Patterns()] {
		tv.ShowColor(sl.Patch.Signal, sl.Patch.Color, sl.Patch.Rel)
		if l := sl.Patch.Level; l == 100 || l == 10 || l == 50 {
			res.Missed = append(res.Missed, sl.Patch)
			continue
		}
		res.Got = append(res.Got, follow.Got{Patch: sl.Patch, XYZ: tv.XYZ()})
	}
	if err := guide.AddVideo(s, st, res); err != nil {
		t.Fatal(err)
	}
	for _, want := range []float64{100, 10, 50} {
		st := guide.Next(s)
		if st.Patch == nil || st.Patch.Level != want || st.Video != nil || !strings.Contains(st.Message, "3 patterns") || !strings.Contains(st.Message, "slow meter") {
			t.Fatalf("want %v%%: %+v", want, st)
		}
		tv.Show(st.Patch.Signal)
		guide.Rescore(s, s.AddReading(session.Reading{Level: want, XYZ: tv.XYZ(), Eval: guide.Evaluate(s, *st.Patch, tv.XYZ())}))
	}
	if st := guide.Next(s); st.Phase == guide.PhaseBefore {
		t.Errorf("still at %+v", st)
	}
	for _, r := range s.Readings {
		if r.Level == 90 && (r.Eval.TargetY < 900 || r.Eval.TargetY > 1100) {
			t.Errorf("90%% scored against %.0f nits", r.Eval.TargetY)
		}
	}
}

// The control finder, from the question to the first gray, over the API.
func TestFinderInDemo(t *testing.T) {
	srv, h := videoSession(t, time.Nanosecond)
	srv.simTV.PointScale = 0.75
	srv.sess.Phase = guide.PhaseFineAsk
	post(t, h, "/api/fine", map[string]any{"points": 20})
	if w := post(t, h, "/api/finder", map[string]any{"run": true}); w.Code != 200 {
		t.Fatal(w.Body)
	}
	for i := 0; i < 12; i++ {
		st := state(t, h)
		switch {
		case strings.HasPrefix(st.Step.Phase, "fine:"):
			if f := st.Session.Finder; len(f.Map) < 2 {
				t.Errorf("found %+v", f)
			}
			return
		case st.Step.Kind == "video":
			post(t, h, "/api/video/start", nil)
			if st := waitVideo(t, h); st.Video != nil {
				t.Fatal(st.Video.Error)
			}
		case st.Step.Kind == "adjust":
			if st.Step.Where == nil && st.Session.Setup.TV != "" {
				t.Error("no directions")
			}
			var cs []change
			for _, c := range st.Step.Changes {
				cs = append(cs, change{Control: c.Control, Value: c.To})
			}
			post(t, h, "/api/adjust", map[string]any{"changes": cs})
		}
	}
	t.Fatalf("stuck at %+v", state(t, h).Step)
}
