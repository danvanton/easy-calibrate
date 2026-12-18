// Package meter is the meter driver interface and its drivers: ArgyllCMS
// spotread (run as a separate program, never linked) and a simulated meter
// for trying the app without hardware.
package meter

import (
	"context"
	"time"

	"github.com/danvanton/easy-calibrate/internal/colorsci"
)

// Reading is one measurement.
type Reading struct {
	XYZ  colorsci.XYZ `json:"xyz"`
	Raw  string       `json:"raw"` // the driver's own output line, kept so math can be redone later
	Time time.Time    `json:"time"`
}

// Meter is what the rest of the app needs from any meter.
type Meter interface {
	// Read takes one reading of whatever is on screen.
	Read(ctx context.Context) (Reading, error)
	// Describe says which meter and settings are in use, for the session record.
	Describe() string
	Close() error
}
