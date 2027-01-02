package server

import (
	"testing"
	"testing/fstest"
	"time"
)

// "The TV stops before that" is kept, logged and known to the next session.
func TestEndOfControl(t *testing.T) {
	h := New(Config{SessionDir: t.TempDir(), SimDelay: time.Nanosecond}, fstest.MapFS{}).Handler()
	start := map[string]any{"setup": map[string]any{"tv": "Some TV", "format": "hdr10"}, "meter": map[string]any{"kind": "sim"}}
	if w := post(t, h, "/api/session", start); w.Code != 200 {
		t.Fatal(w.Body)
	}
	for range 20 {
		if st := state(t, h); st.Step.Kind == "adjust" {
			break
		}
		if w := post(t, h, "/api/read", nil); w.Code != 200 {
			t.Fatal(w.Body)
		}
	}
	c := state(t, h).Step.Changes[0]
	if w := post(t, h, "/api/end", map[string]any{"control": c.Control, "value": c.To}); w.Code != 409 {
		t.Errorf("the value asked for taken as the end: %d", w.Code)
	}
	at := c.From + c.Delta/2
	if w := post(t, h, "/api/end", map[string]any{"control": c.Control, "value": at}); w.Code != 200 {
		t.Fatal(w.Body)
	}
	st := state(t, h)
	if len(st.Session.Ends) != 1 || st.Session.Controls[c.Control] != c.From || !st.Step.AtEnd || st.Step.Changes[0].To != at {
		t.Errorf("ends %+v, %s at %v, step %+v", st.Session.Ends, c.Control, st.Session.Controls[c.Control], st.Step)
	}
	if w := post(t, h, "/api/adjust", map[string]any{"control": c.Control, "value": at}); w.Code != 200 {
		t.Fatal(w.Body)
	}
	if st := state(t, h); st.Session.Controls[c.Control] != at || st.Step.Kind != "read" {
		t.Errorf("after setting it: %+v", st.Step)
	}
	if w := post(t, h, "/api/session", start); w.Code != 200 {
		t.Fatal(w.Body)
	}
	if st := state(t, h); len(st.Session.Ends) != 1 {
		t.Error("the next session doesn't know it")
	}
}
