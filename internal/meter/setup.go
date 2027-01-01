package meter

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/danvanton/easy-calibrate/internal/tools"
)

// One-time setup a meter can need, so nobody has to use a command line for it.

// DriverInstaller returns ArgyllCMS's USB driver installer if it came with the
// download (Windows only), or "".
func DriverInstaller() string {
	return tools.Bundled("argyll", "usb", "ArgyllCMS_install_USB")
}

// InstallDriver opens the driver installer. Windows asks the user for
// permission first. It returns once the installer has started.
func InstallDriver() error {
	p := DriverInstaller()
	if p == "" {
		return errors.New("this copy of Easy Calibrate has no meter driver: use the ready-made Windows download, or see ArgyllCMS's Windows install notes")
	}
	return runElevated(p)
}

// InstallVendorData runs ArgyllCMS's oeminst, which copies the display types
// of a Spyder4, Spyder5 or i1Display Pro out of the maker's own software: from file (the
// maker's installer), or from the installed software if file is empty. The data
// stays on this computer; Easy Calibrate never ships it.
func InstallVendorData(ctx context.Context, spotreadHint, file string) error {
	sr, err := FindSpotread(spotreadHint)
	if err != nil {
		return err
	}
	if real, err := filepath.EvalSymlinks(sr); err == nil {
		sr = real
	}
	bin := filepath.Join(filepath.Dir(sr), "oeminst"+filepath.Ext(sr))
	if _, err := os.Stat(bin); err != nil {
		return fmt.Errorf("ArgyllCMS's oeminst was not found next to %s", sr)
	}
	var args []string
	if file != "" {
		st, err := os.Stat(file)
		if err != nil {
			return fmt.Errorf("can't open that file: %w", err)
		}
		if !st.Mode().IsRegular() || st.Size() == 0 {
			return fmt.Errorf("%s is not an installer file", file)
		}
		// Absolute, so a name can't be taken for an option.
		if file, err = filepath.Abs(file); err != nil {
			return err
		}
		args = append(args, file)
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = os.Environ()
	if os.Getenv("USER") == "" { // oeminst stops without it on Linux
		cmd.Env = append(cmd.Env, "USER=user")
	}
	out, err := cmd.CombinedOutput()
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return errors.New("reading the meter maker's data took too long")
	}
	what := "the meter maker's software was not found on this computer. Give the path of the installer you downloaded or got with the meter"
	if file != "" {
		what = "no meter data was found in that file. Is it the maker's installer for your meter?"
	}
	if s := strings.TrimSpace(string(out)); s != "" {
		what += " (" + lastLines(s, 2) + ")"
	}
	return errors.New(what)
}
