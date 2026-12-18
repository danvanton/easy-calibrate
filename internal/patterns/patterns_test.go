package patterns

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGrayscalePlan(t *testing.T) {
	plan := Grayscale(HDR10, 10)
	if len(plan) != 11 {
		t.Fatalf("want 11 patches, got %d", len(plan))
	}
	if plan[0].Code10 != 64 || plan[10].Code10 != 940 {
		t.Fatalf("endpoints C%d..C%d", plan[0].Code10, plan[10].Code10)
	}
	seen := map[string]bool{}
	for _, p := range plan {
		if seen[p.Title] || seen[p.File] {
			t.Fatalf("duplicate name %q", p.File)
		}
		seen[p.Title], seen[p.File] = true, true
	}
	if plan[8].File != "09 - HDR10 80% gray (C765).mp4" {
		t.Fatalf("unexpected name %q", plan[8].File)
	}
	if n := len(Grayscale(SDR, 5)); n != 21 {
		t.Fatalf("5%% plan has %d patches", n)
	}
}

func TestRawFrame(t *testing.T) {
	w, h := 64, 36
	b := RawFrame(w, h, 0.25, 500)
	if len(b) != 2*(w*h+2*(w/2)*(h/2)) {
		t.Fatalf("size %d", len(b))
	}
	at := func(x, y int) int { return int(b[2*(y*w+x)]) | int(b[2*(y*w+x)+1])<<8 }
	if at(w/2, h/2) != 500 || at(0, 0) != 64 {
		t.Fatalf("center %d corner %d", at(w/2, h/2), at(0, 0))
	}
	x0, y0, x1, y1 := WindowRect(3840, 2160, 0.10)
	area := float64((x1-x0)*(y1-y0)) / (3840 * 2160)
	if area < 0.095 || area > 0.105 || x0%2 != 0 || y0%2 != 0 {
		t.Fatalf("window %d,%d-%d,%d area %.3f", x0, y0, x1, y1, area)
	}
}

// TestGenerateSmall encodes a tiny plan with the real ffmpeg, if present, and
// checks the decoded code values and the HDR signalling.
func TestGenerateSmall(t *testing.T) {
	if _, err := FindFFmpeg(""); err != nil {
		t.Skip("ffmpeg not installed")
	}
	dir := t.TempDir()
	o := Options{Format: HDR10, Step: 50, Width: 320, Height: 180, Window: 0.1,
		Duration: 4 * time.Second, OutDir: dir, Verify: true}
	plan, err := Generate(context.Background(), o, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan) != 3 {
		t.Fatalf("plan %d", len(plan))
	}
	for _, name := range []string{"README.txt", "SHA256SUMS.txt", plan[1].File} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	probe, err := exec.LookPath("ffprobe")
	if err != nil {
		return
	}
	out, err := exec.Command(probe, "-v", "error", "-show_entries",
		"stream=color_transfer,color_primaries,pix_fmt:format_tags=title:format=duration",
		"-of", "default=nw=1", filepath.Join(dir, plan[1].File)).CombinedOutput()
	if err != nil {
		t.Fatalf("ffprobe: %v %s", err, out)
	}
	s := string(out)
	for _, want := range []string{"smpte2084", "bt2020", "yuv420p10le", plan[1].Title} {
		if !strings.Contains(s, want) {
			t.Errorf("ffprobe output missing %q:\n%s", want, s)
		}
	}
}

func TestGenerateRejectsBadSizes(t *testing.T) {
	for _, o := range []Options{
		{Width: 3841, Height: 2160},
		{Width: 100000, Height: 100000},
		{Width: 3840, Height: 2160, Window: 2},
		{Width: 3840, Height: 2160, Step: 0.01},
	} {
		o.OutDir = t.TempDir()
		if _, err := Generate(context.Background(), o, nil); err == nil {
			t.Errorf("%+v: expected an error", o)
		}
	}
}
