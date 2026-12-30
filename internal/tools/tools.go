// Package tools finds the outside programs that come with the download
// (ArgyllCMS and ffmpeg). A copy built from source has none, and falls back to
// what is installed on the computer.
package tools

import (
	"os"
	"path/filepath"
	"runtime"
)

// executable is replaced in tests.
var executable = os.Executable

// Bundled returns the path of a program that came with the download, such as
// Bundled("argyll", "bin", "spotread"), or "" if there is none. ".exe" is
// added on Windows.
func Bundled(elem ...string) string {
	exe, err := executable()
	if err != nil {
		return ""
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	dir := filepath.Dir(exe)
	rel := filepath.Join(elem...)
	if runtime.GOOS == "windows" {
		rel += ".exe"
	}
	for _, root := range []string{
		filepath.Join(dir, "tools"),
		filepath.Join(dir, "..", "Resources", "tools"), // inside a Mac app
	} {
		p := filepath.Join(root, rel)
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}
