package tools

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestBundled(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	name := "ffmpeg"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	defer func() { executable = os.Executable }()
	for _, c := range []struct{ exe, tool string }{
		{"folder/EasyCalibrate", "folder/tools/" + name},
		{"Easy Calibrate.app/Contents/MacOS/easycal", "Easy Calibrate.app/Contents/Resources/tools/" + name},
	} {
		exe, tool := filepath.Join(root, filepath.FromSlash(c.exe)), filepath.Join(root, filepath.FromSlash(c.tool))
		executable = func() (string, error) { return exe, nil }
		if got := Bundled("ffmpeg"); got != "" {
			t.Fatalf("%s: found %s before it exists", c.exe, got)
		}
		for _, p := range []string{exe, tool} {
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, nil, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if got := Bundled("ffmpeg"); got != tool {
			t.Fatalf("%s: got %q, want %q", c.exe, got, tool)
		}
	}
}
