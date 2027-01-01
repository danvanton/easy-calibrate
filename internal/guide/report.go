package guide

import (
	"fmt"
	"math"
	"strings"

	"github.com/danvanton/easy-calibrate/internal/patterns"
	"github.com/danvanton/easy-calibrate/internal/session"
)

const (
	tintLimit  = 15.0  // percent a channel may be off before a passing step is flagged
	lightLimit = 25.0  // percent the darker grays may be off on average
	brightSDR  = 300.0 // nits; brighter than SDR usually is
)

// TintNote says what a passing score hides about a gray step. Errors are
// scored against peak white, so a dark step can pass with a strong tint.
func TintNote(e session.Eval, pass float64) string {
	if e.DE >= pass || e.Y <= 0 {
		return ""
	}
	if e.Y < minColorNits {
		return "Too dark for the meter to judge its color."
	}
	var off []string
	for _, c := range []struct {
		name string
		v    float64
	}{{"red", e.Balance.R}, {"green", e.Balance.G}, {"blue", e.Balance.B}} {
		if math.Abs(c.v-100) > tintLimit {
			off = append(off, fmt.Sprintf("%s is at %.0f%%", c.name, c.v))
		}
	}
	if len(off) == 0 {
		return ""
	}
	return "Passes because it is dark, but it has a tint: " + strings.Join(off, ", ") + "."
}

// BrightNote mentions a very bright SDR white right after it was first read,
// while it is still easy to change. How bright to go is the user's choice, so
// this is only a note and nothing waits for it.
func BrightNote(s *session.Session) string {
	if s.Setup.Format == patterns.HDR10 || len(s.Readings) == 0 {
		return ""
	}
	if s.Stops[prepKey(prepBacklight)] == prepDone {
		return "" // they have said they like it
	}
	r := s.Readings[len(s.Readings)-1]
	if r.Level != 100 || r.Color != "" || r.XYZ.Y <= brightSDR || (r.Phase != PhaseBefore && r.Phase != PhaseWhite) {
		return ""
	}
	return fmt.Sprintf("White measures %s nits. That is brighter than SDR usually is (100 to 200 in a dark room), and fine if you like it that way: everything is measured against your own white. If you'd rather have it dimmer, lower the TV's Backlight now, not Brightness, and redo this reading.", nits(r.XYZ.Y))
}

// ReportAdvice explains what is left after the final sweep that the white
// balance controls can't fix.
func ReportAdvice(s *session.Session, final map[float64]session.Eval) []string {
	var out []string
	peak, ok := final[100]
	if !ok {
		return nil
	}
	if s.Setup.Format == patterns.HDR10 {
		out = append(out, fmt.Sprintf("Peak white measures %s nits. HDR steps that ask for more than that are shown at the TV's own maximum.", nits(peak.Y)))
	} else {
		out = append(out, fmt.Sprintf("White measures %s nits. For SDR in a dark room, 100 to 200 is usual, but how bright is up to you. The TV's Backlight setting changes it.", nits(peak.Y)))
	}
	sum, n := 0.0, 0
	for _, p := range s.Plan() {
		if e, ok := final[p.Level]; ok && p.Level >= 10 && p.Level <= 50 && e.TargetY > 0 {
			sum += e.LumErrPct
			n++
		}
	}
	if n == 0 || math.Abs(sum/float64(n)) < lightLimit {
		return out
	}
	how := "brighter"
	if sum < 0 {
		how = "darker"
	}
	return append(out, fmt.Sprintf("The grays from 10%% to 50%% are %.0f%% %s than the standard on average. White balance can't fix that. The TV's Gamma and Brightness settings can: change one, then measure again.", math.Abs(sum/float64(n)), how))
}
