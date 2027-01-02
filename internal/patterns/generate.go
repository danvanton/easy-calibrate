package patterns

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/danvanton/easy-calibrate/internal/tools"
)

// Options controls pattern file generation.
type Options struct {
	Format   Format
	Step     float64 // gray step in percent (10 or 5)
	Color    bool    // also make the color patches
	Width    int     // default 3840
	Height   int     // default 2160
	Window   float64 // window area as a fraction of the screen (0.10 = 10 %); 1 = full field
	Duration time.Duration
	Videos   bool    // also make the videos that have every pattern in one file
	Hold     float64 // seconds per pattern in those
	OutDir   string
	FFmpeg   string // path to ffmpeg; found on PATH if empty
	// HDR10 static metadata.
	MaxDML  int // mastering display max luminance, nits (default 1000)
	MaxCLL  int // default 1000
	MaxFALL int // default 400
	Verify  bool
}

func (o *Options) defaults() {
	if o.Format == "" {
		o.Format = HDR10
	}
	if o.Step == 0 {
		o.Step = 10
	}
	if o.Width == 0 || o.Height == 0 {
		o.Width, o.Height = 3840, 2160
	}
	if o.Window <= 0 {
		o.Window = 0.10
	}
	if o.Duration <= 0 {
		o.Duration = 10 * time.Minute
	}
	if o.MaxDML == 0 {
		o.MaxDML = 1000
	}
	if o.MaxCLL == 0 {
		o.MaxCLL = 1000
	}
	if o.MaxFALL == 0 {
		o.MaxFALL = 400
	}
}

func (o *Options) validate() error {
	if o.Width < 16 || o.Height < 16 || o.Width > 7680 || o.Height > 4320 {
		return fmt.Errorf("size %dx%d is out of range (16x16 to 7680x4320)", o.Width, o.Height)
	}
	if o.Width%2 != 0 || o.Height%2 != 0 {
		return fmt.Errorf("size %dx%d must be even in both directions (4:2:0 video)", o.Width, o.Height)
	}
	if o.Window > 1 {
		return fmt.Errorf("window %.0f%% is more than the whole screen", o.Window*100)
	}
	if o.Step < 1 || o.Step > 50 {
		return fmt.Errorf("gray step %g%% is out of range (1 to 50)", o.Step)
	}
	if o.Duration > 3*time.Hour {
		return fmt.Errorf("files longer than 3 hours aren't needed")
	}
	return nil
}

// Progress is reported after each file.
type Progress struct {
	Done  int    `json:"done"`
	Total int    `json:"total"`
	File  string `json:"file"`
}

// FindFFmpeg returns the ffmpeg that came with the download, or else the one
// on the PATH.
func FindFFmpeg(hint string) (string, error) {
	if hint != "" {
		if _, err := os.Stat(hint); err == nil {
			return hint, nil
		}
		return "", fmt.Errorf("ffmpeg not found at %s", hint)
	}
	if p := tools.Bundled("ffmpeg"); p != "" {
		return p, nil
	}
	if p, err := exec.LookPath("ffmpeg"); err == nil {
		return p, nil
	}
	return "", errors.New("ffmpeg not found: use a ready-made Easy Calibrate download, which includes it, or install it (with libx265) and make sure it is on your PATH")
}

// WindowRect returns the centered window in pixels, aligned to even
// coordinates so 4:2:0 chroma stays uniform inside and outside it.
func WindowRect(w, h int, area float64) (x0, y0, x1, y1 int) {
	if area >= 1 {
		return 0, 0, w, h
	}
	s := math.Sqrt(area)
	ww := int(math.Round(float64(w)*s/2)) * 2
	wh := int(math.Round(float64(h)*s/2)) * 2
	x0 = (w - ww) / 2 &^ 1
	y0 = (h - wh) / 2 &^ 1
	return x0, y0, x0 + ww, y0 + wh
}

// RawFrame returns one yuv420p10le frame: a window at the given 10-bit code
// values on a video-black (code 64) background with neutral chroma.
func RawFrame(w, h int, area float64, y, cb, cr int) []byte {
	x0, y0, x1, y1 := WindowRect(w, h, area)
	buf := make([]byte, 0, 2*(w*h+2*(w/2)*(h/2)))
	plane := func(w, h, x0, y0, x1, y1, bg, fg int) {
		row, inside := make([]byte, 2*w), make([]byte, 2*w)
		for x := 0; x < w; x++ {
			binary.LittleEndian.PutUint16(row[2*x:], uint16(bg))
			v := bg
			if x >= x0 && x < x1 {
				v = fg
			}
			binary.LittleEndian.PutUint16(inside[2*x:], uint16(v))
		}
		for y := 0; y < h; y++ {
			if y >= y0 && y < y1 {
				buf = append(buf, inside...)
			} else {
				buf = append(buf, row...)
			}
		}
	}
	plane(w, h, x0, y0, x1, y1, 64, y)
	plane(w/2, h/2, x0/2, y0/2, x1/2, y1/2, 512, cb)
	plane(w/2, h/2, x0/2, y0/2, x1/2, y1/2, 512, cr)
	return buf
}

func x265Params(o Options, fps int) string {
	common := []string{
		"range=limited", "repeat-headers=1", fmt.Sprintf("keyint=%d", fps), fmt.Sprintf("min-keyint=%d", fps),
		"scenecut=0", "aq-mode=0", "qp=1", "log-level=error",
	}
	if o.Format == HDR10 {
		// Mastering display: P3-D65 primaries, in units of 0.00002; luminance in 0.0001 nits.
		md := fmt.Sprintf("G(13250,34500)B(7500,3000)R(34000,16000)WP(15635,16450)L(%d,1)", o.MaxDML*10000)
		return strings.Join(append([]string{
			"colorprim=bt2020", "transfer=smpte2084", "colormatrix=bt2020nc",
			"hdr10=1", "hdr10-opt=0",
			"master-display=" + md,
			fmt.Sprintf("max-cll=%d,%d", o.MaxCLL, o.MaxFALL),
		}, common...), ":")
	}
	return strings.Join(append([]string{
		"colorprim=bt709", "transfer=bt709", "colormatrix=bt709",
	}, common...), ":")
}

func colorTags(f Format) []string {
	if f == HDR10 {
		return []string{"-color_primaries", "bt2020", "-color_trc", "smpte2084", "-colorspace", "bt2020nc", "-color_range", "tv"}
	}
	return []string{"-color_primaries", "bt709", "-color_trc", "bt709", "-colorspace", "bt709", "-color_range", "tv"}
}

// Generate writes one file per patch into o.OutDir, plus a README and a
// checksum list. It returns the plan it wrote.
func Generate(ctx context.Context, o Options, progress func(Progress)) ([]Patch, error) {
	o.defaults()
	if err := o.validate(); err != nil {
		return nil, err
	}
	ff, err := FindFFmpeg(o.FFmpeg)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(o.OutDir, 0o755); err != nil {
		return nil, err
	}
	tmp, err := os.MkdirTemp("", "easycal-patterns-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)

	plan := Grayscale(o.Format, o.Step)
	if o.Color {
		plan = append(plan, Colors(o.Format, len(plan)+1)...)
	}
	var videos []Video
	if o.Videos {
		videos = []Video{CheckVideo(o.Format, o.Step, o.Color, o.Hold), FinderVideo(o.Format, o.Hold)}
	}
	total := len(plan) + len(videos)
	var sums bytes.Buffer
	finish := func(n int, file string) error {
		sum, err := fileSHA256(filepath.Join(o.OutDir, file))
		if err != nil {
			return err
		}
		fmt.Fprintf(&sums, "%s  %s\n", sum, file)
		if progress != nil {
			progress(Progress{Done: n, Total: total, File: file})
		}
		return nil
	}
	for i, p := range plan {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		out := filepath.Join(o.OutDir, p.File)
		if err := encodePatch(ctx, ff, tmp, o, p, out); err != nil {
			return nil, fmt.Errorf("%s: %w", p.File, err)
		}
		if o.Verify {
			if err := VerifyFile(ctx, ff, out, o, p); err != nil {
				return nil, fmt.Errorf("%s: %w", p.File, err)
			}
		}
		if err := finish(i+1, p.File); err != nil {
			return nil, err
		}
	}
	for i, v := range videos {
		out := filepath.Join(o.OutDir, v.File)
		if err := encodeVideo(ctx, ff, tmp, o, v, out); err != nil {
			return nil, fmt.Errorf("%s: %w", v.File, err)
		}
		if o.Verify {
			if err := verifyVideo(ctx, ff, out, o, v); err != nil {
				return nil, fmt.Errorf("%s: %w", v.File, err)
			}
		}
		if err := finish(len(plan)+i+1, v.File); err != nil {
			return nil, err
		}
	}
	removeOldNames(o)
	if err := os.WriteFile(filepath.Join(o.OutDir, "SHA256SUMS.txt"), sums.Bytes(), 0o644); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(o.OutDir, "README.txt"), []byte(readme(o, plan, videos)), 0o644); err != nil {
		return nil, err
	}
	return plan, nil
}

var oldName = regexp.MustCompile(`^[0-9a-f]{64}  (\d\d - (SDR|HDR10) [^/\\]+\.mp4)$`)

// removeOldNames takes away the files that an earlier version made in the same
// folder under other names, or there would be two of each. Only files in the
// list that version left are touched.
func removeOldNames(o Options) {
	b, err := os.ReadFile(filepath.Join(o.OutDir, "SHA256SUMS.txt"))
	if err != nil {
		return
	}
	for _, line := range strings.Split(string(b), "\n") {
		if m := oldName.FindStringSubmatch(strings.TrimSpace(line)); m != nil && m[2] == o.Format.Label() {
			_ = os.Remove(filepath.Join(o.OutDir, m[1]))
		}
	}
}

func encodePatch(ctx context.Context, ff, tmp string, o Options, p Patch, out string) error {
	// Encode a few seconds once, then repeat that segment without re-encoding.
	// A flat field compresses to almost nothing, so the files stay small.
	seg, err := encodedSegment(ctx, ff, tmp, o, p, fileRate, segment)
	if err != nil {
		return err
	}
	loops := max(int(math.Ceil(o.Duration.Seconds()/segment))-1, 0)
	return run(ctx, ff, append([]string{"-hide_banner", "-loglevel", "error", "-y",
		"-stream_loop", strconv.Itoa(loops), "-i", filepath.Join(tmp, seg), "-c", "copy"}, outputArgs(p.Title, out)...)...)
}

// outputArgs are for writing a finished file.
func outputArgs(title, out string) []string {
	return []string{"-map_metadata", "-1", "-metadata", "title=" + title,
		"-metadata", "comment=Easy Calibrate pattern. Do not transcode.",
		"-movflags", "+faststart", "-tag:v", "hvc1", out}
}

// encodedSegment returns the name of the file in tmp that has a few seconds of
// a pattern, made the first time it is needed.
func encodedSegment(ctx context.Context, ff, tmp string, o Options, p Patch, fps, seconds int) (string, error) {
	name := fmt.Sprintf("segment-%d-%d-%d-%d-%d.mp4", fps, seconds, p.Code10, p.Cb10, p.Cr10)
	path := filepath.Join(tmp, name)
	if _, err := os.Stat(path); err == nil {
		return name, nil
	}
	return name, encodeSegment(ctx, ff, tmp, o, p, fps, seconds, path)
}

// encodeSegment encodes the start of a pattern.
func encodeSegment(ctx context.Context, ff, tmp string, o Options, p Patch, fps, seconds int, seg string) error {
	raw := filepath.Join(tmp, "frame.yuv")
	if err := os.WriteFile(raw, RawFrame(o.Width, o.Height, o.Window, p.Code10, p.Cb10, p.Cr10), 0o644); err != nil {
		return err
	}
	// The raw frame is tagged with its color space on the way in as well as
	// out. Without that, ffmpeg 8 takes it for some other matrix and converts
	// it, which shifts every color (grays survive).
	args := []string{"-hide_banner", "-loglevel", "error", "-y"}
	args = append(args, colorTags(o.Format)...)
	args = append(args,
		"-f", "rawvideo", "-pix_fmt", "yuv420p10le", "-s", fmt.Sprintf("%dx%d", o.Width, o.Height),
		"-r", strconv.Itoa(fps), "-stream_loop", "-1", "-i", raw, "-t", strconv.Itoa(seconds),
		"-c:v", "libx265", "-preset", "ultrafast", "-profile:v", "main10", "-pix_fmt", "yuv420p10le",
		"-x265-params", x265Params(o, fps))
	args = append(args, colorTags(o.Format)...)
	args = append(args, "-tag:v", "hvc1", "-an", seg)
	return run(ctx, ff, args...)
}

// VerifyFile decodes the first frame and checks the window and background
// code values, so a bad encoder build can't silently shift levels.
func VerifyFile(ctx context.Context, ff, path string, o Options, p Patch) error {
	return verifyAt(ctx, ff, path, o, p, "0")
}

// verifyAt does the same for the frame at a time, in seconds.
func verifyAt(ctx context.Context, ff, path string, o Options, p Patch, seek string) error {
	o.defaults()
	cmd := exec.CommandContext(ctx, ff, "-hide_banner", "-loglevel", "error", "-ss", seek, "-i", path,
		"-frames:v", "1", "-f", "rawvideo", "-pix_fmt", "yuv420p10le", "-")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("decode check failed: %v: %s", err, strings.TrimSpace(stderr.String()))
	}
	b := stdout.Bytes()
	w, h := o.Width, o.Height
	if len(b) < 2*(w*h+2*(w/2)*(h/2)) {
		return fmt.Errorf("decode check: short frame (%d bytes)", len(b))
	}
	at := func(x, y int) int { return int(binary.LittleEndian.Uint16(b[2*(y*w+x):])) }
	if got := at(w/2, h/2); got != p.Code10 {
		return fmt.Errorf("decode check: window is C%d, want C%d", got, p.Code10)
	}
	if o.Window < 1 {
		if got := at(2, 2); got != 64 {
			return fmt.Errorf("decode check: background is C%d, want C64", got)
		}
	}
	for i, want := range []int{p.Cb10, p.Cr10} {
		plane := w*h + i*(w/2)*(h/2)
		if got := int(binary.LittleEndian.Uint16(b[2*(plane+(h/4)*(w/2)+w/4):])); got != want {
			return fmt.Errorf("decode check: %s is %d, want %d", [2]string{"Cb", "Cr"}[i], got, want)
		}
		if o.Window < 1 {
			if got := int(binary.LittleEndian.Uint16(b[2*(plane+w/2+1):])); got != 512 {
				return fmt.Errorf("decode check: background chroma is %d, want 512 (neutral)", got)
			}
		}
	}
	return nil
}

func run(ctx context.Context, bin string, args ...string) error {
	cmd := exec.CommandContext(ctx, bin, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	cmd.Stdout = io.Discard
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func readme(o Options, plan []Patch, videos []Video) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Easy Calibrate %s patterns\r\n\r\n", o.Format.Label())
	fmt.Fprintf(&b, "%dx%d, %d fps, HEVC Main 10, %s window on video black, about %d minutes each.\r\n",
		o.Width, o.Height, fileRate, windowLabel(o.Window), int(o.Duration.Minutes()+0.5))
	if o.Format == HDR10 {
		fmt.Fprintf(&b, "HDR10 static metadata: P3-D65 mastering primaries, MaxDML %d nits, MaxCLL %d, MaxFALL %d.\r\n",
			o.MaxDML, o.MaxCLL, o.MaxFALL)
	} else {
		b.WriteString("SDR, Rec.709.\r\n")
	}
	b.WriteString("\r\nCopy this folder as is to a USB stick formatted as FAT32 or NTFS. Many TVs can't\r\nread exFAT and may say the stick is damaged.\r\n\r\nThen play the files in the TV's own media player.\r\n")
	b.WriteString("Do not play them through a media server that might transcode: that changes the levels.\r\n")
	b.WriteString("Easy Calibrate tells you which file to play at each step.\r\n\r\n")
	for _, v := range videos {
		fmt.Fprintf(&b, "%s\r\n", v.File)
	}
	for _, p := range plan {
		fmt.Fprintf(&b, "%s\r\n", p.File)
	}
	if len(videos) > 0 {
		b.WriteString("\r\nFiles 00 and 99 show many patterns one after another. Play them from the start and\r\ndon't pause them.\r\n")
	}
	b.WriteString("\r\nSHA256SUMS.txt lists a checksum for each file, to check the copy.\r\n")
	return b.String()
}

func windowLabel(a float64) string {
	if a >= 1 {
		return "full field"
	}
	return fmt.Sprintf("%s%%", trimFloat(a*100))
}
