package server

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/danvanton/easy-calibrate/internal/colorsci"
	"github.com/danvanton/easy-calibrate/internal/follow"
)

// videoReading is one reading taken while a video played.
type videoReading struct {
	Start float64 `json:"start"` // seconds since the user pressed Start
	End   float64 `json:"end"`
	X     float64 `json:"X"`
	Y     float64 `json:"Y"`
	Z     float64 `json:"Z"`
	Error string  `json:"error,omitempty"`
}

// recorder passes readings on and keeps them, because a video that isn't
// found leaves nothing else to tell why.
type recorder struct {
	follow.Source
	seen     func(readings int, nits float64)
	readings []videoReading
}

// Read implements follow.Source.
func (r *recorder) Read(ctx context.Context) (colorsci.XYZ, string, error) {
	start := r.Now()
	c, raw, err := r.Source.Read(ctx)
	if ctx.Err() != nil {
		return c, raw, err // stopped halfway
	}
	got := videoReading{Start: start, End: r.Now(), X: c.X, Y: c.Y, Z: c.Z}
	if err != nil {
		got.Error = err.Error()
	}
	r.readings = append(r.readings, got)
	if err == nil {
		r.seen(len(r.readings), c.Y)
	}
	return c, raw, err
}

// save writes the readings of a video that gave no result to dir, if there is one.
func (r *recorder) save(dir, session, file, why string, found bool) error {
	if len(r.readings) == 0 || dir == "" {
		return nil
	}
	b, err := json.MarshalIndent(map[string]any{
		"session": session, "file": file, "error": why, "found": found, "readings": r.readings,
	}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	name := fmt.Sprintf("%s-not-read.json", time.Now().Format("20060102-150405.000"))
	return os.WriteFile(filepath.Join(dir, name), b, 0o644)
}
