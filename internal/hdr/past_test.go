package hdr

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// Results are still there after the app was quit, and say which is in use.
func TestPast(t *testing.T) {
	s, dir := NewSim(), t.TempDir()
	r := runner(t, s, dir)
	measured(t, r, s)
	id := r.State().ID
	if _, err := r.PastRun(id); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("one that isn't over: %v", err)
	}
	must(t, r.Apply(Options{Curve: true, Colors: true}))
	was := wait(t, r)
	must(t, r.Close())
	for name, text := range map[string]string{
		"20260101-000000-refused.json": `{"beforeScore":{},"beforeResult":[{}]}`, // never gave a result
		"20260101-000001.json":         `{"phase":"place","guide":{"mode":"HDR"}}`,
		"20260101-000002.json":         `{`,
	} {
		must(t, os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644))
	}

	r = runner(t, s, dir)
	all := r.Past()
	if len(all) != 1 || all[0].ID != id || *all[0].AfterScore != *was.AfterScore || len(all[0].AfterResult) != len(was.AfterResult) || all[0].Before != nil {
		t.Fatalf("after a restart: %+v", all)
	}
	if all[0].NewPeak != was.NewPeak || all[0].Started().Format("20060102-150405") != id {
		t.Errorf("peak %v, started %v", all[0].NewPeak, all[0].Started())
	}
	if !r.InUse()[was.Profile] {
		t.Error("the correction that is on isn't marked")
	}
	must(t, s.SetDefault(simKey, SimOriginal)) // in Windows' own settings
	if len(r.InUse()) != 0 {
		t.Error("marked, though another profile was picked")
	}
	must(t, s.SetDefault(simKey, was.Profile))
	must(t, r.UndoNow(simKey))
	if len(r.InUse()) != 0 || len(r.Past()) != 1 {
		t.Error("after taking it off, the results should stay and not be in use")
	}
	for _, bad := range []string{"../undo", "undo", "20260101-000001", ""} {
		if _, err := r.PastRun(bad); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%q: %v", bad, err)
		}
	}
}
