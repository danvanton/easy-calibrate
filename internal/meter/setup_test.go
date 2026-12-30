package meter

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestInstallVendorData(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake oeminst is a shell script")
	}
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	write := func(name, text string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	sr := write("spotread", "#!/bin/sh\n")
	write("oeminst", "#!/bin/sh\necho \"[$1]\" >> '"+log+"'\ncase \"$1\" in *bad*) echo nothing found; exit 1;; esac\n")
	good, bad, empty := write("setup.exe", "x"), write("bad.exe", "x"), write("empty.exe", "")

	ctx := context.Background()
	for _, f := range []string{"", good} {
		if err := InstallVendorData(ctx, sr, f); err != nil {
			t.Errorf("%q: %v", f, err)
		}
	}
	if err := InstallVendorData(ctx, sr, bad); err == nil || !strings.Contains(err.Error(), "nothing found") {
		t.Errorf("bad file: %v", err)
	}
	// oeminst crashes on an empty file, so it must not be run.
	if err := InstallVendorData(ctx, sr, empty); err == nil {
		t.Error("empty file accepted")
	}
	got, _ := os.ReadFile(log)
	if want := "[]\n[" + good + "]\n[" + bad + "]\n"; string(got) != want {
		t.Errorf("oeminst runs:\n%swant:\n%s", got, want)
	}
}
