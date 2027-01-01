package guide

import (
	"strings"
	"testing"

	"github.com/danvanton/easy-calibrate/internal/patterns"
	"github.com/danvanton/easy-calibrate/internal/session"
)

// A monitor's red is usually at its maximum already, so the others come down.
func TestMonitorRange(t *testing.T) {
	s := session.New(session.Setup{Monitor: true}, "")
	e := session.Eval{Y: 100}
	e.Balance.R, e.Balance.G, e.Balance.B = 92, 102, 106
	sug, _ := suggest(s, s.Setup.GainControls(), e)
	if sug.Control == "Red" || sug.To >= 100 || !strings.Contains(sug.Why, "Red has nothing more to give") {
		t.Errorf("%+v", sug)
	}
	s.Controls["Red"] = 97
	e.Balance.G, e.Balance.B = 104, 104
	if sug, _ = suggest(s, s.Setup.GainControls(), e); sug.To > 100 {
		t.Errorf("past the end of the range: %+v", sug)
	}
}

func TestWords(t *testing.T) {
	s := session.New(session.Setup{Monitor: true}, "")
	for in, want := range map[string]string{
		"Wait for the picture to settle, then press Read. White comes first.":                                                                     "The app shows the pattern and reads it. White comes first.",
		"The 50% gray reading is almost black (0.01 nits). Is “50% gray” playing, and is the meter on the pattern? If not, fix that and redo it.": "The 50% gray reading is almost black (0.01 nits). Is the meter flat on the square in the middle of the screen? If not, fix that and redo it.",
	} {
		if got := Words(s, in); got != want {
			t.Errorf("%q", got)
		}
	}
	s.Setup.Monitor = false
	if got := Words(s, "the TV"); got != "the TV" {
		t.Error(got)
	}
}

// A monitor's Hue and Saturation may start at 50, so without values the app
// asks for them instead of counting from 0.
func TestMonitorColorStart(t *testing.T) {
	s := session.New(session.Setup{Monitor: true, Color: true, Format: patterns.SDR}, "")
	s.Phase, s.Cycle = ColorPhase("Magenta"), 1
	p, _ := s.ColorPatch("Magenta")
	c := p.Rel.Scale(100)
	c.Y *= 0.8 // far off
	s.Readings = append(s.Readings, session.Reading{ID: 1, Phase: s.Phase, Cycle: 1, Color: "Magenta", XYZ: c, Eval: evaluateColor(s, p, c)})
	st := Next(s)
	if st.Kind != "enter" || len(st.Controls) != 2 || strings.Contains(st.Message, "TV") {
		t.Fatalf("%+v", st)
	}
	for _, c := range st.Controls {
		if err := s.Correct(c, 50); err != nil {
			t.Fatal(err)
		}
	}
	if st = Next(s); st.Kind != "adjust" || st.Changes[0].From != 50 || len(s.Adjustments) != 0 {
		t.Errorf("%+v", st)
	}
	s.Readings[0].Eval.SatPct = 10
	if st = Next(s); strings.Contains(st.Message, "sRGB") {
		t.Errorf("this isn't a wide color space: %s", st.Message)
	}
	s.Readings[0].Eval.SatPct = 40
	if st = Next(s); !strings.Contains(st.Message, "stronger than sRGB") {
		t.Errorf("nothing about the color space: %s", st.Message)
	}
}
