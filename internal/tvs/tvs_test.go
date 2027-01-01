package tvs

import (
	"strings"
	"testing"

	"github.com/danvanton/easy-calibrate/internal/meter"
)

func TestFind(t *testing.T) {
	for name, want := range map[string]bool{
		"Hisense 55U8H": true, "hisense 65u8h": true, "Hisense U8H 75\"": true, "55-U8H": true,
		"": false, "Hisense 55U8HQ": false, "Hisense 55U8K": false, "Samsung S95B": false,
	} {
		if got := Find(name) != nil; got != want {
			t.Errorf("Find(%q) = %v", name, got)
		}
	}
}

func TestProfilesAreComplete(t *testing.T) {
	seen := map[string]string{}
	for _, p := range profiles {
		if p.Name == "" || p.Open == "" || len(p.Models) == 0 || len(p.Sources) == 0 {
			t.Errorf("%q needs a name, models, how to open the menu, and sources", p.Name)
		}
		for _, m := range p.Models {
			if m != strings.ToUpper(m) || strings.ContainsAny(m, " -") {
				t.Errorf("%s: model %q must be one uppercase word", p.Name, m)
			}
			if seen[m] != "" {
				t.Errorf("%s is in both %s and %s", m, seen[m], p.Name)
			}
			seen[m] = p.Name
		}
		if sc := p.Screen; sc != nil && (meter.ScreenName(sc.Type) == "" || sc.Why == "" || sc.Files == "" || !strings.HasPrefix(sc.FilesURL, "https://")) {
			t.Errorf("%s: screen is incomplete: %+v", p.Name, sc)
		}
		for k, pl := range p.Places {
			switch k {
			case Picture, Gamma, WhiteBalance2, WhiteBalance10, WhiteBalance20, ColorTuner:
			default:
				t.Errorf("%s: unknown place %q", p.Name, k)
			}
			if len(pl.Path) == 0 || pl.Pick == "" || strings.ContainsAny(pl.Fill("Red", "Gain", "10"), "{}") {
				t.Errorf("%s: %s is incomplete: %+v", p.Name, k, pl)
			}
		}
		for _, s := range p.Setup {
			if s.Name == "" || len(s.Path) == 0 {
				t.Errorf("%s: setup entry %+v is incomplete", p.Name, s)
			}
		}
	}
}
