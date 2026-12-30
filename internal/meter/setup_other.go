//go:build !windows

package meter

import "errors"

func runElevated(string) error {
	return errors.New("the meter driver is only needed on Windows")
}
