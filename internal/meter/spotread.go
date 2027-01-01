package meter

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/danvanton/easy-calibrate/internal/colorsci"
	"github.com/danvanton/easy-calibrate/internal/tools"
)

// Mode is how spotread is driven.
type Mode string

const (
	// Session keeps one spotread running and presses a key for each reading.
	// Fast (the meter is opened once) and the default on macOS and Linux.
	Session Mode = "session"
	// OneShot starts spotread with -O for each reading. Slower, but it does not
	// depend on sending key presses through a pipe, which Windows consoles
	// don't always accept. The default on Windows.
	OneShot Mode = "oneshot"
)

// DefaultMode is the mode used when none is configured.
func DefaultMode() Mode {
	if runtime.GOOS == "windows" {
		return OneShot
	}
	return Session
}

// SpotreadConfig configures the ArgyllCMS driver.
type SpotreadConfig struct {
	Path        string        // spotread executable; searched for if empty
	DisplayType string        // spotread -y value, e.g. "l" or "e"; meter default if empty
	Correction  string        // .ccss or .ccmx file passed with -X
	Screen      string        // kind of screen, such as ScreenQLED; only for the record
	ExtraArgs   []string      // anything else, passed through as is
	Mode        Mode          //
	Timeout     time.Duration // per reading; Spyder5 readings near black can be slow
}

// Spotread drives ArgyllCMS spotread as a separate program. ArgyllCMS is AGPL
// licensed: Easy Calibrate only runs it as a separate program and never links
// its code. The downloads include it, with its license and source.
type Spotread struct {
	cfg  SpotreadConfig
	path string

	mu     sync.Mutex
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	out    *outBuf
	exited chan struct{}
}

var resultRE = regexp.MustCompile(`Result is XYZ:\s*([-+0-9.eE]+)\s+([-+0-9.eE]+)\s+([-+0-9.eE]+)`)

const readyPrompt = "to take a reading"

// FindSpotread returns the spotread that came with the download, or else looks
// on the PATH and in the usual ArgyllCMS install places.
func FindSpotread(hint string) (string, error) {
	if hint != "" {
		if _, err := os.Stat(hint); err == nil {
			return hint, nil
		}
		return "", fmt.Errorf("spotread not found at %s", hint)
	}
	if p := tools.Bundled("argyll", "bin", "spotread"); p != "" {
		return p, nil
	}
	if p, err := exec.LookPath("spotread"); err == nil {
		return p, nil
	}
	var globs []string
	switch runtime.GOOS {
	case "windows":
		globs = []string{`C:\Program Files\Argyll*\bin\spotread.exe`, `C:\Program Files (x86)\Argyll*\bin\spotread.exe`,
			`C:\Argyll*\bin\spotread.exe`, `C:\ProgramData\chocolatey\bin\spotread.exe`}
	case "darwin":
		globs = []string{"/Applications/Argyll*/bin/spotread", "/opt/homebrew/bin/spotread", "/usr/local/bin/spotread"}
	default:
		globs = []string{"/usr/bin/spotread", "/usr/local/bin/spotread", "/opt/Argyll*/bin/spotread"}
	}
	for _, g := range globs {
		if m, _ := filepath.Glob(g); len(m) > 0 {
			return m[len(m)-1], nil
		}
	}
	return "", errors.New("ArgyllCMS spotread not found: use a ready-made Easy Calibrate download, which includes it, install ArgyllCMS (argyllcms.com), or set its path in Setup")
}

// NewSpotread prepares the driver. Nothing is started until the first Read.
func NewSpotread(cfg SpotreadConfig) (*Spotread, error) {
	p, err := FindSpotread(cfg.Path)
	if err != nil {
		return nil, err
	}
	if cfg.Mode == "" {
		cfg.Mode = DefaultMode()
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 90 * time.Second
	}
	return &Spotread{cfg: cfg, path: p}, nil
}

func (s *Spotread) args() []string {
	// -e emissive (absolute nits), -x print Yxy so the raw line is readable.
	a := []string{"-e", "-x"}
	if s.cfg.DisplayType != "" {
		a = append(a, "-y", s.cfg.DisplayType)
	}
	if s.cfg.Correction != "" {
		a = append(a, "-X", s.cfg.Correction)
	}
	return append(a, s.cfg.ExtraArgs...)
}

// Describe implements Meter.
func (s *Spotread) Describe() string {
	d := fmt.Sprintf("ArgyllCMS spotread (%s mode) %s", s.cfg.Mode, strings.Join(s.args(), " "))
	if n := ScreenName(s.cfg.Screen); n != "" {
		d += ", screen type: " + n
	}
	return d
}

// Read implements Meter.
func (s *Spotread) Read(ctx context.Context) (Reading, error) {
	ctx, cancel := context.WithTimeout(ctx, s.cfg.Timeout)
	defer cancel()
	if s.cfg.Mode == OneShot {
		return s.readOnce(ctx)
	}
	return s.readSession(ctx)
}

func (s *Spotread) readOnce(ctx context.Context) (Reading, error) {
	cmd := exec.CommandContext(ctx, s.path, append(s.args(), "-O")...)
	out, err := cmd.CombinedOutput()
	r, perr := ParseResult(string(out))
	if perr == nil {
		return r, nil
	}
	if ctx.Err() != nil {
		return Reading{}, fmt.Errorf("spotread timed out: %s", lastLines(string(out), 3))
	}
	if err != nil {
		return Reading{}, fmt.Errorf("spotread failed (%v): %s", err, lastLines(string(out), 3))
	}
	return Reading{}, perr
}

func (s *Spotread) start() error {
	cmd := exec.Command(s.path, s.args()...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	ob := newOutBuf()
	cmd.Stdout, cmd.Stderr = ob, ob
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("starting spotread: %w", err)
	}
	exited := make(chan struct{})
	go func() { _ = cmd.Wait(); close(exited) }()
	s.cmd, s.stdin, s.out, s.exited = cmd, stdin, ob, exited
	return nil
}

func (s *Spotread) readSession(ctx context.Context) (Reading, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cmd == nil {
		if err := s.start(); err != nil {
			return Reading{}, err
		}
	}
	// Wait for spotread to say it is ready for a key press.
	if err := s.out.waitFor(ctx, s.exited, func(t string) bool { return strings.Contains(t, readyPrompt) }); err != nil {
		tail := lastLines(s.out.String(), 4)
		s.stopLocked()
		return Reading{}, fmt.Errorf("spotread not ready (%v): %s", err, tail)
	}
	mark := s.out.Len()
	if _, err := io.WriteString(s.stdin, " "); err != nil {
		s.stopLocked()
		return Reading{}, fmt.Errorf("sending key to spotread: %w", err)
	}
	var result Reading
	var failed string
	err := s.out.waitFor(ctx, s.exited, func(t string) bool {
		t = t[mark:]
		if r, err := ParseResult(t); err == nil {
			result = r
			return true
		}
		if i := strings.Index(strings.ToLower(t), "failed"); i >= 0 && strings.Contains(t[i:], "\n") {
			failed = lastLines(t, 3)
			return true
		}
		return false
	})
	if failed != "" {
		// spotread now waits for "retry or give up"; start fresh next time.
		s.stopLocked()
		return Reading{}, fmt.Errorf("reading failed: %s", failed)
	}
	if err != nil {
		tail := lastLines(s.out.String(), 4)
		s.stopLocked()
		return Reading{}, fmt.Errorf("no reading (%v): %s", err, tail)
	}
	// Leave only the text after this result in the buffer, so the next wait
	// sees the next prompt.
	s.out.trimTo(mark)
	return result, nil
}

// ParseResult finds the last "Result is XYZ" line in spotread output.
func ParseResult(text string) (Reading, error) {
	m := resultRE.FindAllStringSubmatchIndex(text, -1)
	if len(m) == 0 {
		return Reading{}, errors.New("no result in spotread output")
	}
	last := m[len(m)-1]
	vals := [3]float64{}
	for i := 0; i < 3; i++ {
		v, err := strconv.ParseFloat(text[last[2+2*i]:last[3+2*i]], 64)
		if err != nil {
			return Reading{}, err
		}
		vals[i] = v
	}
	lineEnd := strings.IndexByte(text[last[0]:], '\n')
	raw := text[last[0]:]
	if lineEnd >= 0 {
		raw = raw[:lineEnd]
	}
	return Reading{XYZ: colorsci.XYZ{X: vals[0], Y: vals[1], Z: vals[2]}, Raw: strings.TrimSpace(raw), Time: time.Now()}, nil
}

// Close implements Meter.
func (s *Spotread) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopLocked()
	return nil
}

func (s *Spotread) stopLocked() {
	if s.cmd == nil {
		return
	}
	_, _ = io.WriteString(s.stdin, "q")
	_ = s.stdin.Close()
	select {
	case <-s.exited:
	case <-time.After(3 * time.Second):
		_ = s.cmd.Process.Kill()
		<-s.exited
	}
	s.cmd, s.stdin, s.out, s.exited = nil, nil, nil, nil
}

func lastLines(s string, n int) string {
	if strings.TrimSpace(s) == "" {
		return "spotread printed nothing. Is the meter plugged in, and (on Windows) is ArgyllCMS's USB driver installed?"
	}
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	for i := range lines {
		lines[i] = strings.TrimSpace(lines[i])
	}
	return strings.Join(lines, " | ")
}

// outBuf collects a child's output and wakes waiters on every write.
type outBuf struct {
	mu     sync.Mutex
	buf    bytes.Buffer
	notify chan struct{}
}

func newOutBuf() *outBuf { return &outBuf{notify: make(chan struct{})} }

func (o *outBuf) Write(p []byte) (int, error) {
	o.mu.Lock()
	n, _ := o.buf.Write(p)
	close(o.notify)
	o.notify = make(chan struct{})
	o.mu.Unlock()
	return n, nil
}

func (o *outBuf) String() string { o.mu.Lock(); defer o.mu.Unlock(); return o.buf.String() }
func (o *outBuf) Len() int       { o.mu.Lock(); defer o.mu.Unlock(); return o.buf.Len() }

// trimTo drops everything before the result just consumed, keeping later text.
func (o *outBuf) trimTo(mark int) {
	o.mu.Lock()
	defer o.mu.Unlock()
	rest := o.buf.String()[mark:]
	if m := resultRE.FindStringIndex(rest); m != nil {
		end := strings.IndexByte(rest[m[1]:], '\n')
		if end >= 0 {
			rest = rest[m[1]+end+1:]
		} else {
			rest = rest[m[1]:]
		}
	}
	o.buf.Reset()
	o.buf.WriteString(rest)
}

func (o *outBuf) waitFor(ctx context.Context, exited <-chan struct{}, done func(string) bool) error {
	for {
		o.mu.Lock()
		text := o.buf.String()
		ch := o.notify
		o.mu.Unlock()
		if done(text) {
			return nil
		}
		select {
		case <-ch:
		case <-exited:
			// One last look, the final output may have arrived with the exit.
			if done(o.String()) {
				return nil
			}
			return errors.New("spotread exited")
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}
