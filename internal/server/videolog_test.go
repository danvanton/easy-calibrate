package server

import (
	"context"
	"encoding/json"
	"math/rand"
	"os"
	"path/filepath"
	"testing"

	"github.com/danvanton/easy-calibrate/internal/follow"
	"github.com/danvanton/easy-calibrate/internal/meter"
	"github.com/danvanton/easy-calibrate/internal/patterns"
)

// A video that is never found leaves its readings behind.
func TestKeepReadingsOfUnreadVideo(t *testing.T) {
	v := patterns.CheckVideo(patterns.HDR10, 10, true, 0)
	src := &follow.Sim{TV: meter.NewSimTV(true), Video: v, Starts: 1e6, Takes: follow.SpyderLike(rand.New(rand.NewSource(1)))}
	shown := 0
	rec := &recorder{Source: src, seen: func(n int, _ float64) { shown = n }}
	_, err := follow.Follow(context.Background(), rec, v, func(follow.Status) {})
	if err == nil || shown == 0 {
		t.Fatalf("%v, %d readings shown", err, shown)
	}
	dir := filepath.Join(t.TempDir(), "video")
	if err := rec.save(dir, "s", v.File, err.Error(), false); err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*-not-read.json"))
	if len(files) != 1 {
		t.Fatal(files)
	}
	b, _ := os.ReadFile(files[0])
	var got struct {
		File, Error string
		Readings    []videoReading
	}
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if got.File != v.File || got.Error == "" || len(got.Readings) != shown || got.Readings[1].End <= got.Readings[1].Start {
		t.Errorf("kept %d of %d readings of %q", len(got.Readings), shown, got.File)
	}
}
