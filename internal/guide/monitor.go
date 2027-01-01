package guide

import (
	"math"
	"regexp"
	"slices"
	"strings"

	"github.com/danvanton/easy-calibrate/internal/session"
)

// Computer monitors. The app shows the patterns on the monitor itself and
// reads them without anyone pressing Read (web/static/screen.js). The steps
// are those of an SDR TV, except that
//
//   - Brightness is how much light the monitor gives, not how dark grays look,
//     so it is left where the user wants it;
//   - there is one Red, Green and Blue control each, usually from 0 to 100 and
//     often starting at the top, and no Offset or multi-point white balance;
//   - the color tuner has no Brightness.

// limitOf is where a control stops having an effect: what was learned, and for
// a monitor's Red, Green and Blue also the ends of their range.
func limitOf(s *session.Session, control string) session.Limit {
	l := s.Limits[control]
	if s.Setup.Monitor && slices.Contains(s.Setup.GainControls(), control) {
		up, down := s.Setup.RGBMax, 0.0
		if l.Up != nil {
			up = math.Min(up, *l.Up)
		}
		if l.Down != nil {
			down = math.Max(down, *l.Down)
		}
		l = session.Limit{Up: &up, Down: &down}
	}
	return l
}

// The step texts are written for a TV that plays pattern files. These turn
// them into what happens with a monitor, in this order.
var monitorTexts = []struct {
	re *regexp.Regexp
	to string
}{
	{regexp.MustCompile(`Play (“[^”]*”)(?: on the TV)?(?:, wait for it to settle)?, then press Read\.`), "The app shows $1 and reads it."},
	{regexp.MustCompile(`Play “[^”]*”, then press Read, so that`), "The app reads it again, so that"},
	{regexp.MustCompile(`Play “[^”]*” and press Read to check your change\.|Keep the same pattern playing and press Read to check your change\.`), "The app reads it again to check your change."},
	{regexp.MustCompile(`Play “[^”]*”\. Keep`), "Keep"},
	{regexp.MustCompile(`Make sure the TV is playing “[^”]*”, wait for it to settle, then press Read\.`), "Check that the meter is flat on the square. The app then reads it again."},
	{regexp.MustCompile(` Then press Read, with the same pattern playing\.`), " The app keeps reading."},
	{regexp.MustCompile(` From here the files go in order\.`), ""},
	{regexp.MustCompile(`Is “[^”]*” playing, and is the meter on the pattern\?`), "Is the meter flat on the square in the middle of the screen?"},
	{regexp.MustCompile(`Was the TV still playing “[^”]*”\?`), "Did the meter slip off the square, or was something covering it?"},
	{regexp.MustCompile(`^Adjust Gain \(round \d+\)$`), "Adjust red, green and blue"},
	{regexp.MustCompile(`^Set the best Gain values$`), "Set the best red, green and blue"},
	{regexp.MustCompile(`Open the TV's white balance menu \(2-point\),`), "In the monitor's menu, set the color temperature to the choice that lets you change red, green and blue (often called User or Custom),"},
	{regexp.MustCompile(`Open the TV's color tuner \([^)]*\),`), "Open the monitor's color settings for single colors (often called 6-axis color),"},
	{regexp.MustCompile(`lower the TV's Backlight now, not Brightness,`), "lower the monitor's Brightness now"},
	{regexp.MustCompile(`TV's Backlight setting`), "monitor's Brightness setting"},
	{regexp.MustCompile(`The TV's Gamma and Brightness settings can:`), "The monitor's Gamma setting can:"},
	{regexp.MustCompile(` Brightness can't fix that without spoiling the dark parts\.`), ""},
	{regexp.MustCompile(`TVs differ`), "Monitors differ"},
	{regexp.MustCompile(`\bTV\b`), "monitor"},
}

// Words rewrites a text of the guidance for what is being calibrated.
func Words(s *session.Session, text string) string {
	if !s.Setup.Monitor || text == "" {
		return text
	}
	for _, t := range monitorTexts {
		text = t.re.ReplaceAllString(text, t.to)
	}
	return strings.TrimSpace(text)
}

// reword applies Words to everything a step says.
func reword(s *session.Session, st *Step) {
	if !s.Setup.Monitor {
		return
	}
	st.Title, st.Message = Words(s, st.Title), Words(s, st.Message)
	for i := range st.Changes {
		c := &st.Changes[i]
		c.Text, c.Why = Words(s, c.Text), Words(s, c.Why)
	}
}
