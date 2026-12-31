package winshell

import (
	"path/filepath"
	"testing"
)

// Opening something for real would put a window on the screen, so this only
// checks that a failure is reported as one.
func TestOpenMissingFile(t *testing.T) {
	const fileNotFound Error = 2
	if err := Open(filepath.Join(t.TempDir(), "missing.txt")); err != fileNotFound {
		t.Fatalf("got %v, want %v", err, fileNotFound)
	}
}
