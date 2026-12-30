package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

const detachedEnv = "EASYCAL_DETACHED"

// detachFromApp restarts the program outside the Mac app that opened it, and
// reports whether the caller should exit. macOS starts an app only once: while
// it runs, opening it again does nothing, so someone who closed the browser
// page could not get it back. With the opened app gone, opening it again starts
// a second copy, which finds the first and shows its page.
func detachFromApp() bool {
	exe, err := os.Executable()
	if err != nil || os.Getenv(detachedEnv) != "" || filepath.Base(filepath.Dir(exe)) != "MacOS" ||
		filepath.Ext(filepath.Dir(filepath.Dir(filepath.Dir(exe)))) != ".app" {
		return false
	}
	cmd := exec.Command(exe, os.Args[1:]...)
	cmd.Env = append(os.Environ(), detachedEnv+"=1")
	// A new session, so macOS doesn't stop it along with the app.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if home, err := os.UserHomeDir(); err == nil {
		if f, err := os.OpenFile(filepath.Join(home, "Library", "Logs", "Easy Calibrate.log"),
			os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); err == nil {
			defer f.Close()
			cmd.Stdout, cmd.Stderr = f, f
		}
	}
	return cmd.Start() == nil
}
