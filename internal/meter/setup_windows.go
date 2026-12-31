package meter

import (
	"errors"
	"fmt"

	"github.com/danvanton/easy-calibrate/internal/winshell"
)

// runElevated opens a program that needs the Windows permission prompt.
func runElevated(path string) error {
	err := winshell.OpenElevated(path)
	if errors.Is(err, winshell.ErrAccessDenied) {
		return errors.New("the driver was not installed: Windows permission was not given")
	}
	if err != nil {
		return fmt.Errorf("could not open the driver installer (%w)", err)
	}
	return nil
}
