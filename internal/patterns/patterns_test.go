package patterns

import (
	"context"
	"math"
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

func TestColorPlan(t *testing.T) {
	// 75 % color bars: the standard 8-bit red (65, 100, 212) times four, plus rounding.
	red := Colors(SDR, 12)[1]
	if red.Color != "Red" || red.Index != 13 || red.Code10 != 204 || red.Cb10 != 435 || red.Cr10 != 848 {
		t.Fatalf("SDR red %+v", red)
	}
	// Each patch decodes to the color it stands for.
	want := map[Format]map[string][2]float64{
		SDR:   {"White": {0.3127, 0.3290}, "Red": {0.640, 0.330}, "Green": {0.300, 0.600}, "Blue": {0.150, 0.060}},
		HDR10: {"White": {0.3127, 0.3290}, "Red": {0.680, 0.320}, "Green": {0.265, 0.690}, "Blue": {0.150, 0.060}},
	}
	for f, colors := range want {
		for _, p := range Colors(f, 1) {
			w, ok := colors[p.Color]
			if !ok {
				continue
			}
			x, y := p.Rel.Chromaticity()
			if math.Abs(x-w[0]) > 0.003 || math.Abs(y-w[1]) > 0.003 {
				t.Errorf("%s %s decodes to %.4f, %.4f, want %v", f, p.Color, x, y, w)
			}
		}
	}
	for _, f := range []Format{SDR, HDR10} {
		if y := Colors(f, 1)[0].Rel.Y; math.Abs(y-1) > 0.005 {
			t.Errorf("%s white Y %v, want 1", f, y)
		}
	}
}

func TestRawFrame(t *testing.T) {
	w, h := 64, 36
	b := RawFrame(w, h, 0.25, 500, 400, 600)
	if len(b) != 2*(w*h+2*(w/2)*(h/2)) {
		t.Fatalf("size %d", len(b))
	}
	at := func(x, y int) int { return int(b[2*(y*w+x)]) | int(b[2*(y*w+x)+1])<<8 }
	if at(w/2, h/2) != 500 || at(0, 0) != 64 {
		t.Fatalf("center %d corner %d", at(w/2, h/2), at(0, 0))
	}
	chroma := func(plane, x, y int) int {
		i := 2 * (w*h + plane*(w/2)*(h/2) + y*(w/2) + x)
		return int(b[i]) | int(b[i+1])<<8
	}
	if chroma(0, w/4, h/4) != 400 || chroma(1, w/4, h/4) != 600 || chroma(0, 0, 0) != 512 || chroma(1, 0, 0) != 512 {
		t.Fatalf("chroma %d %d, corners %d %d", chroma(0, w/4, h/4), chroma(1, w/4, h/4), chroma(0, 0, 0), chroma(1, 0, 0))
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
	o := Options{Format: HDR10, Step: 50, Color: true, Width: 320, Height: 180, Window: 0.1,
		Duration: 4 * time.Second, OutDir: dir, Verify: true}
	plan, err := Generate(context.Background(), o, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan) != 3+7 {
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

// SDR colors use another matrix than HDR10; Verify checks they come out exact.
func TestGenerateSDRColors(t *testing.T) {
	if _, err := FindFFmpeg(""); err != nil {
		t.Skip("ffmpeg not installed")
	}
	o := Options{Format: SDR, Step: 50, Color: true, Width: 320, Height: 180, Window: 0.1,
		Duration: 2 * time.Second, OutDir: t.TempDir(), Verify: true}
	if _, err := Generate(context.Background(), o, nil); err != nil {
		t.Fatal(err)
	}
}

func TestOnScreen(t *testing.T) {
	g := OnScreen(Grayscale(SDR, 10))
	if p := g[1]; *p.RGB != [3]int{26, 26, 26} || p.Signal != 26.0/255 || p.Level != 10 {
		t.Errorf("10%%: %+v", p)
	}
	if p := g[10]; *p.RGB != [3]int{255, 255, 255} || p.Signal != 1 {
		t.Errorf("100%%: %+v", p)
	}
	c := OnScreen(Colors(SDR, 12))
	if p := c[6]; p.Color != "Yellow" || *p.RGB != [3]int{191, 191, 0} || math.Abs(p.Rel.Y-0.9278) > 0.001 {
		t.Errorf("yellow: %+v", p)
	}
}
