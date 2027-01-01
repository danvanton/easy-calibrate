// Package tvs knows where settings are in the menus of particular TVs. Each
// TV is a JSON file in profiles/. A TV without one still works: the guidance
// then names the setting and the user finds it.
package tvs

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"strings"
	"unicode"
)

//go:embed profiles/*.json
var files embed.FS

// Places the guidance sends people to.
const (
	Picture        = "picture" // Brightness and Contrast
	Gamma          = "gamma"
	WhiteBalance2  = "whiteBalance2"
	WhiteBalance10 = "whiteBalance10"
	WhiteBalance20 = "whiteBalance20"
	ColorTuner     = "colorTuner"
)

// Place is where one menu is. Path holds names documented for this TV.
// Likely holds the names after it that come from similar TVs or owners'
// reports, which the UI marks as unconfirmed.
type Place struct {
	Path   []string `json:"path"`
	Likely []string `json:"likely,omitempty"`
	// Pick says what to do once there. {color}, {c} (its initial), {part}
	// (Gain, Offset, Hue...) and {level} are filled in.
	Pick string `json:"pick,omitempty"`
	Note string `json:"note,omitempty"`
	// NoteLevels limits Note to a range of gray levels, in percent.
	NoteLevels *[2]float64 `json:"noteLevels,omitempty"`
}

// Setting is a setting to look up during Setup.
type Setting struct {
	Name string   `json:"name"`
	Path []string `json:"path"`
	Note string   `json:"note,omitempty"`
}

// Source says where names in a profile come from.
type Source struct {
	URL string `json:"url"`
	For string `json:"for"`
}

// Screen is what lights the screen, which a meter has to know.
type Screen struct {
	Type string `json:"type"` // one of the kinds in package meter
	Why  string `json:"why"`  // who says so
	// Files says which correction files there are for this model, and FilesURL
	// where. They can't come with the app: they have no license.
	Files    string `json:"files"`
	FilesURL string `json:"filesUrl"`
}

// HDRMode is one of a monitor's picture modes for HDR.
type HDRMode struct {
	Name string `json:"name"`
	// Open is what can be changed in it: extras, dimming, temp, brightness,
	// contrast or rgb. See internal/hdr/adjust.go.
	Open []string `json:"open"`
}

// End is how far a control goes; nil if that isn't known.
type End struct {
	Up   *float64 `json:"up,omitempty"`
	Down *float64 `json:"down,omitempty"`
}

// Profile is one TV family's menus.
type Profile struct {
	Name       string   `json:"name"`
	Models     []string `json:"models"`            // whole words matched against the TV name
	Open       string   `json:"open"`              // how to open the menu
	Monitor    bool     `json:"monitor,omitempty"` // a computer monitor, not a TV
	RGBMax     float64  `json:"rgbMax,omitempty"`  // highest value of a monitor's Red, Green and Blue
	FinePoints int      `json:"finePoints,omitempty"`
	// Ends is where controls stop, by session.EndName. Only what was seen on
	// such a TV: the user is asked about the others when it matters.
	Ends      map[string]End   `json:"ends,omitempty"`
	Screen    *Screen          `json:"screen,omitempty"`
	Places    map[string]Place `json:"places"`
	SetupNote string           `json:"setupNote,omitempty"`
	Setup     []Setting        `json:"setup,omitempty"`
	// HDR is how to set a monitor before calibrating it in HDR.
	HDR []string `json:"hdr,omitempty"`
	// HDRModes are a monitor's HDR picture modes.
	HDRModes []HDRMode `json:"hdrModes,omitempty"`
	// SDR is the same for correcting it with a color profile, with HDR off.
	SDR     []string `json:"sdr,omitempty"`
	Sources []Source `json:"sources"`
}

var profiles = mustLoad()

func mustLoad() []Profile {
	entries, err := files.ReadDir("profiles")
	if err != nil {
		panic(err)
	}
	var out []Profile
	for _, e := range entries {
		b, err := files.ReadFile("profiles/" + e.Name())
		if err != nil {
			panic(err)
		}
		var p Profile
		d := json.NewDecoder(bytes.NewReader(b))
		d.DisallowUnknownFields() // a misspelled key would silently drop directions
		if err := d.Decode(&p); err != nil {
			panic(fmt.Sprintf("TV profile %s: %v", e.Name(), err))
		}
		out = append(out, p)
	}
	return out
}

// Find returns the profile for a TV name as the user typed it ("Hisense
// 55U8H"), or nil. Models match whole words only, because a near-identical
// name can be a different TV: the European U8HQ has other software.
func Find(tv string) *Profile {
	words := strings.FieldsFunc(strings.ToUpper(tv), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	for i := range profiles {
		for _, m := range profiles[i].Models {
			for _, w := range words {
				if w == m {
					return &profiles[i]
				}
			}
		}
	}
	return nil
}

// Fill puts the control's details into a Pick text.
func (p Place) Fill(color, part, level string) string {
	initial := ""
	if color != "" {
		initial = color[:1]
	}
	return strings.NewReplacer("{color}", color, "{c}", initial, "{part}", part, "{level}", level).Replace(p.Pick)
}
