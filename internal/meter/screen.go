package meter

import (
	"bufio"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Kinds of screen. A colorimeter sees red, green and blue through filters that
// don't match the eye exactly, and how far off it is depends on what lights
// the screen. So meters have a setting for some of these, and take a
// correction file for the rest.
const (
	ScreenLED  = "led"     // LCD with white LEDs
	ScreenWide = "wide"    // LCD with LEDs for more color, without quantum dots
	ScreenQLED = "qled"    // LCD with quantum dots
	ScreenOLED = "oled"    // white OLED
	ScreenRGB  = "rgboled" // OLED with red, green and blue pixels, as in laptops
	ScreenQD   = "qdoled"  // QD-OLED
	ScreenCCFL = "ccfl"    // LCD with fluorescent tubes
	ScreenTube = "tube"    // plasma or CRT
)

// screens are their names, and how ArgyllCMS's list words a setting for them.
// Only a setting made for that kind of screen counts: a near miss is no better
// than the meter's usual setting, and harder to notice.
var screens = []struct {
	id, name  string
	want, not *regexp.Regexp
}{
	{ScreenLED, "Ordinary LED", regexp.MustCompile(`(?i)white led|standard led|\bwled\b`), regexp.MustCompile(`(?i)phosphor|pfs|wide|quantum|oled`)},
	{ScreenWide, "Wide color LED", regexp.MustCompile(`(?i)\bpfs\b|wide gamut led`), nil},
	{ScreenQLED, "Quantum dot", regexp.MustCompile(`(?i)quantum|\bqled\b`), regexp.MustCompile(`(?i)oled`)},
	{ScreenOLED, "OLED", regexp.MustCompile(`(?i)\bwoled\b|white oled`), nil},
	{ScreenRGB, "Laptop OLED", regexp.MustCompile(`(?i)\boled`), regexp.MustCompile(`(?i)woled|wrgb|white|\bqd|\blg\b`)},
	{ScreenQD, "QD-OLED", regexp.MustCompile(`(?i)\bqd.?oled\b`), nil},
	{ScreenCCFL, "Older LCD", regexp.MustCompile(`(?i)ccfl`), regexp.MustCompile(`(?i)wide|laptop`)},
	{ScreenTube, "Plasma or tube", regexp.MustCompile(`(?i)^(generic )?refresh display|^crt display`), nil},
}

// ScreenName is what a kind of screen is called, or "" if there is no such kind.
func ScreenName(id string) string {
	for _, s := range screens {
		if s.id == id {
			return s.name
		}
	}
	return ""
}

// Type is one display type a meter has: a value for spotread's -y.
type Type struct {
	Sel     string `json:"sel"`
	Name    string `json:"name"`
	Default bool   `json:"default,omitempty"`
}

// Types is what the meter that is plugged in can be set to.
type Types struct {
	Meter string   `json:"meter"`           // ArgyllCMS's name for it, "" if none was found
	Other []string `json:"other,omitempty"` // more meters; only the first is used
	Types []Type   `json:"types"`
	// Match is the type for each kind of screen that has one.
	Match map[string]string `json:"match"`
	// Files is whether it takes spectral correction files (.ccss).
	Files bool `json:"files"`
}

var typeRE = regexp.MustCompile(`^ (?:-y)? +(\S+) +([^:]+): (.+?)(?: \[([^\]]*)\])?$`)

// ParseTypes reads spotread's usage text, which lists the display types of
// the meters plugged in:
//
//	-y n|l                 Spyder5: Generic Non-Refresh Display [Default,CB1]
//	   e                   Spyder5: LCD, White LED Backlight
func ParseTypes(usage string) Types {
	out := Types{Types: []Type{}, Match: map[string]string{}}
	inList := false
	for _, line := range strings.Split(strings.ReplaceAll(usage, "\r", ""), "\n") {
		opt := strings.TrimLeft(line, " ")
		if strings.HasPrefix(line, " -") {
			inList = strings.HasPrefix(opt, "-y ")
			if strings.HasPrefix(opt, "-X ") && strings.Contains(opt, ".ccss") {
				out.Files = true
			}
		}
		if !inList {
			continue
		}
		m := typeRE.FindStringSubmatch(line)
		if m == nil || m[2] == "Other" {
			continue
		}
		if out.Meter == "" {
			out.Meter = m[2]
		}
		if m[2] != out.Meter {
			if n := len(out.Other); n == 0 || out.Other[n-1] != m[2] {
				out.Other = append(out.Other, m[2])
			}
			continue
		}
		sel, _, _ := strings.Cut(m[1], "|")
		out.Types = append(out.Types, Type{Sel: sel, Name: m[3], Default: strings.HasPrefix(m[4], "Default")})
	}
	if out.Meter == "" {
		out.Files = false // without a meter the text lists everything there is
	}
	for _, s := range screens {
		for _, t := range out.Types {
			if s.want.MatchString(t.Name) && (s.not == nil || !s.not.MatchString(t.Name)) {
				out.Match[s.id] = t.Sel
				break
			}
		}
	}
	return out
}

// ListTypes asks spotread what the meter can be set to. It takes no reading.
func ListTypes(ctx context.Context, spotreadHint string) (Types, error) {
	sr, err := FindSpotread(spotreadHint)
	if err != nil {
		return Types{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, sr, "-?")
	pr, pw, err := os.Pipe()
	if err != nil {
		return Types{}, err
	}
	defer pr.Close()
	cmd.Stdout, cmd.Stderr = pw, pw
	err = cmd.Start()
	_ = pw.Close()
	if err != nil {
		return Types{}, err
	}
	// On some systems spotread waits for a key after the last line, so don't
	// wait for it to end by itself.
	var text strings.Builder
	complete := false
	for sc := bufio.NewScanner(pr); sc.Scan(); {
		text.WriteString(sc.Text() + "\n")
		if strings.HasPrefix(sc.Text(), " logfile") {
			complete = true
			break
		}
	}
	timedOut := ctx.Err() != nil
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	if !complete {
		if timedOut {
			return Types{}, errors.New("the meter took too long to answer")
		}
		return Types{}, errors.New("couldn't read the list of display types: " + lastLines(text.String(), 2))
	}
	return ParseTypes(text.String()), nil
}

// Correction is a correction file the user has chosen.
type Correction struct {
	Path string `json:"path"`
	Name string `json:"name"` // what the file says it is for
}

var keywordRE = regexp.MustCompile(`(?m)^(DESCRIPTOR|DISPLAY|TECHNOLOGY) +"([^"]*)"`)

// SaveCorrection checks a spectral correction file (.ccss) and keeps a copy of
// it in dir, so that it is still there when the original is cleaned up.
func SaveCorrection(dir, name string, data []byte) (Correction, error) {
	head := strings.TrimSpace(string(data[:min(len(data), 16)]))
	switch {
	case strings.HasPrefix(head, "CCMX"):
		return Correction{}, errors.New("that is a .ccmx file, which only suits the kind of meter it was made with. Choose a .ccss file, which suits any meter that can use one")
	case !strings.HasPrefix(head, "CCSS"), !strings.Contains(string(data), "BEGIN_DATA"):
		return Correction{}, errors.New("that is not a correction file. Its name should end in .ccss")
	}
	about := map[string]string{}
	for _, m := range keywordRE.FindAllStringSubmatch(string(data), -1) {
		about[m[1]] = strings.TrimSpace(m[2])
	}
	base := strings.TrimSuffix(filepath.Base(strings.ReplaceAll(name, `\`, "/")), filepath.Ext(name))
	base = strings.Trim(regexp.MustCompile(`[^A-Za-z0-9 ()_-]+`).ReplaceAllString(base, "-"), " -")
	if base == "" {
		base = "correction"
	}
	base = strings.TrimSpace(base[:min(len(base), 80)])
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return Correction{}, err
	}
	c := Correction{Path: filepath.Join(dir, base+".ccss"), Name: about["DISPLAY"]}
	// An earlier session may have used another file with the same name.
	for i := 2; ; i++ {
		old, err := os.ReadFile(c.Path)
		if err != nil || string(old) == string(data) {
			break
		}
		c.Path = filepath.Join(dir, base+" "+strconv.Itoa(i)+".ccss")
	}
	if c.Name == "" {
		c.Name = about["DESCRIPTOR"]
	}
	if c.Name == "" {
		c.Name = base
	}
	return c, os.WriteFile(c.Path, data, 0o644)
}
