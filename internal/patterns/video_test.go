package patterns

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestVideoPlans(t *testing.T) {
	for _, c := range []struct {
		v        Video
		patterns int
		name     string
	}{
		{CheckVideo(HDR10, 10, true, 0), 18, "00 - HDR10 all patterns (18 patterns, 16 s each).mp4"},
		{CheckVideo(SDR, 5, false, 31), 21, "00 - SDR all patterns (21 patterns, 30 s each).mp4"},
		{FinderVideo(SDR, 16), 19, "00 - SDR control finder (19 patterns, 16 s each).mp4"},
	} {
		if c.v.Patterns() != c.patterns || c.v.File != c.name {
			t.Errorf("%d patterns in %q", c.v.Patterns(), c.v.File)
		}
		if c.v.Slots[0].Patch.Level != 100 {
			t.Error("white isn't first")
		}
		seen, at := map[string]bool{}, float64(videoLead)
		for i, s := range c.v.Slots {
			key := s.Patch.Name + s.Patch.Color
			if replay := i >= c.patterns; seen[key] != replay {
				t.Errorf("%s: %s at %d, replay %v", c.name, key, i, replay)
			}
			seen[key] = true
			if d := s.End - s.Start; s.Start != at || d < 16 || int(d)%segment != 0 {
				t.Errorf("%s: %s from %v to %v", c.name, key, s.Start, s.End)
			}
			at = s.End
		}
		t.Logf("%s: %d minutes", c.name, c.v.Minutes())
	}
}

// The joined files show each pattern when the app expects it.
func TestGenerateVideos(t *testing.T) {
	if _, err := FindFFmpeg(""); err != nil {
		t.Skip("ffmpeg not installed")
	}
	t.Parallel()
	dir := t.TempDir()
	o := Options{Format: HDR10, Step: 50, Color: true, Width: 320, Height: 180, Window: 0.1,
		Duration: 2 * time.Second, OutDir: dir, Verify: true, Videos: true, Hold: 6}
	last := Progress{}
	if _, err := Generate(context.Background(), o, func(p Progress) { last = p }); err != nil {
		t.Fatal(err)
	}
	if last.Done != 12 || last.Total != 12 {
		t.Errorf("progress %+v", last)
	}
	v := CheckVideo(HDR10, 50, true, 6)
	readme, _ := os.ReadFile(filepath.Join(dir, "README.txt"))
	if !strings.Contains(string(readme), v.File) {
		t.Error("the video isn't in the README")
	}
	if probe, err := exec.LookPath("ffprobe"); err == nil {
		out, err := exec.Command(probe, "-v", "error", "-show_entries", "stream=color_transfer,codec_tag_string:format=duration",
			"-of", "default=nw=1:nk=1", filepath.Join(dir, v.File)).CombinedOutput()
		f := strings.Fields(string(out))
		if err != nil || len(f) != 3 || f[0] != "hvc1" || f[1] != "smpte2084" {
			t.Fatalf("%v %s", err, out)
		}
		if d, _ := strconv.ParseFloat(f[2], 64); d < v.Length-0.1 || d > v.Length+0.1 {
			t.Errorf("%v seconds, want %v", d, v.Length)
		}
	}
}
