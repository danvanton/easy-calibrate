package meter

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// The lines are worded and spaced as ArgyllCMS 3.5.0 prints them
// (inst_show_disptype_options in instappsup.c, and the lists in spyd2.c).
const usageHead = `Measure spot values, Version 3.5.0
usage: spotread [-options] [logfile]
 -c listno            Set instrument port from the following list (default 1)
    1 = 'usb:/bus2/dev8 (Datacolor Spyder5)'
 -pw                  Use projector white point relative brightness and chromatically adjusted mode
`

const usageTail = ` -I illum             Set simulated instrument illumination using FWA (def -i illum):
 -i illum             Choose illuminant for computation of CIE XYZ from spectral reflectance & FWA:
 -X file.ccmx         Apply Colorimeter Correction Matrix
 -X file.ccss         Use Colorimeter Calibration Spectral Samples for calibration
 -Y r|n               Override refresh, non-refresh display mode
 logfile              Optional file to save reading results as text
`

const spyder5Plain = ` -y n|l                Spyder5: Generic Non-Refresh Display [Default,CB1]
    r|c                Spyder5: Generic Refresh Display [CB2]
`

const spyder5Full = spyder5Plain + `    f                  Spyder5: LCD, CCFL Backlight
    L                  Spyder5: Wide Gamut LCD, CCFL Backlight
    e                  Spyder5: LCD, White LED Backlight
    B                  Spyder5: Wide Gamut LCD, RGB LED Backlight
    x                  Spyder5: LCD, CCFL Backlight (Laptop ?)
`

const displayPro = ` -y n|l                i1D3: Non-Refresh display [Default,CB1]
    r|c                i1D3: Refresh display [CB2]
    L                  i1D3: LCD CCFL Wide Gamut IPS (WG CCFL NEC241 271)
    1                  i1D3: LCD CCFL IPS (CCFL AC EIZO HP with CORRECTION)
    h                  i1D3: LCD PFS Phosphor IPS (HP Z24x)
    e                  i1D3: LCD White LED IPS (WLED AC LG Samsung)
    _a                 i1D3: My TV: quantum dot
`

// What a real Spyder5 gave on Windows without the maker's types, next to a
// serial port.
const spyder5Real = ` -y n|l                Spyder5: Generic Non-Refresh Display [Default,CB1]
    r|c                Spyder5: Generic Refresh Display [CB2]
    l|c                Other: l = LCD, c = CRT
`

// Files for both kinds of OLED, as on a real laptop: one for LG's white OLED
// TVs, and one for the kind with red, green and blue pixels.
const spyder5OLED = spyder5Plain + `    a                  Spyder5: LED WOLED (LG OLED 6-Series)
    o                  Spyder5: LED OLED (EDR for OLED created with primaries R, G, B, White)
    b                  Spyder5: LED OLED (Sony PVM_2541 & Samsung Galaxy S7 & LEN4140)
`

func TestParseTypes(t *testing.T) {
	for name, c := range map[string]struct {
		list  string
		meter string
		n     int
		match map[string]string
		other []string
	}{
		"Spyder5":        {spyder5Plain, "Spyder5", 2, map[string]string{ScreenTube: "r"}, nil},
		"a real Spyder5": {spyder5Real, "Spyder5", 2, map[string]string{ScreenTube: "r"}, nil},
		"Spyder5 with the maker's types": {spyder5Full, "Spyder5", 7,
			map[string]string{ScreenTube: "r", ScreenLED: "e", ScreenCCFL: "f"}, nil},
		"Display Pro with the maker's types": {displayPro, "i1D3", 7,
			map[string]string{ScreenTube: "r", ScreenLED: "e", ScreenCCFL: "1", ScreenWide: "h", ScreenQLED: "_a"}, nil},
		"files for two kinds of OLED": {spyder5OLED, "Spyder5", 5,
			map[string]string{ScreenTube: "r", ScreenOLED: "a", ScreenRGB: "b"}, nil},
		"two meters": {spyder5Plain + strings.Replace(displayPro, "-y", "  ", 1), "Spyder5", 2, map[string]string{ScreenTube: "r"}, []string{"i1D3"}},
		"none":       {"", "", 0, map[string]string{}, nil},
	} {
		got := ParseTypes(usageHead + c.list + usageTail)
		if got.Meter != c.meter || len(got.Types) != c.n || !slices.Equal(got.Other, c.other) {
			t.Errorf("%s: got %+v", name, got)
		}
		if len(got.Match) != len(c.match) {
			t.Errorf("%s: matches %v, want %v", name, got.Match, c.match)
		}
		for k, v := range c.match {
			if got.Match[k] != v {
				t.Errorf("%s: %s is %q, want %q", name, k, got.Match[k], v)
			}
		}
		if got.Files != (c.meter != "") {
			t.Errorf("%s: takes files: %v", name, got.Files)
		}
	}
	if d := ParseTypes(usageHead + spyder5Full).Types[0]; d != (Type{Sel: "n", Name: "Generic Non-Refresh Display", Default: true}) {
		t.Errorf("default type: %+v", d)
	}
}

// spotread can wait for a key after its usage text.
func TestListTypesDoesNotWait(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake spotread is a shell script")
	}
	p := filepath.Join(t.TempDir(), "spotread")
	script := "#!/bin/sh\ncat >&2 <<'END'\n" + usageHead + spyder5Full + usageTail + "END\nexec sleep 30\n"
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	got, err := ListTypes(context.Background(), p)
	if err != nil || got.Match[ScreenLED] != "e" {
		t.Fatalf("got %+v, %v", got, err)
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("took %v", d)
	}
}

func TestSaveCorrection(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "corrections")
	file := "CCSS   \n\nDESCRIPTOR \"Not this\"\nDISPLAY \"AORUS FV43U\"\nBEGIN_DATA\n1 2\nEND_DATA\n"
	c, err := SaveCorrection(dir, `..\..\My FV43U.ccss`, []byte(file))
	if err != nil || c.Name != "AORUS FV43U" || c.Path != filepath.Join(dir, "My FV43U.ccss") {
		t.Fatalf("got %+v, %v", c, err)
	}
	if again, err := SaveCorrection(dir, "My FV43U.ccss", []byte(file)); err != nil || again.Path != c.Path {
		t.Errorf("the same file again: %+v, %v", again, err)
	}
	// An earlier session may still use the first one.
	if other, err := SaveCorrection(dir, "My FV43U.ccss", []byte(file+"\n")); err != nil || other.Path == c.Path {
		t.Errorf("another file with the same name: %+v, %v", other, err)
	}
	if c, err := SaveCorrection(dir, "../..", []byte(file)); err != nil || filepath.Dir(c.Path) != dir {
		t.Errorf("odd name: %+v, %v", c, err)
	}
	for _, bad := range []string{"", "CCMX   \nBEGIN_DATA", "CCSS", "<html>"} {
		if _, err := SaveCorrection(dir, "x.ccss", []byte(bad)); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

func TestDescribeSaysScreen(t *testing.T) {
	s := &Spotread{cfg: SpotreadConfig{Mode: OneShot, Screen: ScreenQLED, Correction: "x.ccss"}}
	if d := s.Describe(); !strings.Contains(d, "-X x.ccss") || !strings.HasSuffix(d, "screen type: Quantum dot") {
		t.Error(d)
	}
}
