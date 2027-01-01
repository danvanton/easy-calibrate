package guide

import (
	"strings"
	"testing"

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
		"Play “50% gray” on the TV, wait for it to settle, then press Read. White comes first.":                                                   "The app shows “50% gray” and reads it. White comes first.",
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
