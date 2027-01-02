package guide

import (
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/danvanton/easy-calibrate/internal/colorsci"
	"github.com/danvanton/easy-calibrate/internal/patterns"
	"github.com/danvanton/easy-calibrate/internal/session"
)

// Redoing a reading, for when the TV was still on the wrong pattern (or the
// meter slipped). The guidance goes back to where it was before the reading,
// so nothing it concluded or learned from it is left.

// Redoable returns the IDs of the readings that can be redone now, newest
// first: the newest one, and in a sweep every other step of the same sweep,
// since those don't build on each other. Redoing the newest again and again
// goes further back.
func Redoable(s *session.Session) []int {
	u, ok := undoPoint(s)
	if !ok || isFinder(s.Phase) { // the controls may be out of place for the test
		return nil
	}
	last := s.Readings[len(s.Readings)-1]
	ids := []int{last.ID}
	if last.Phase != PhaseBefore && last.Phase != PhaseSweep {
		return ids
	}
	from := u.SweepFrom
	if u.TouchUp != nil {
		from = max(from, u.TouchUp.From)
	}
	for i := len(s.Readings) - 2; i >= 0; i-- {
		if r := s.Readings[i]; r.Phase == last.Phase && r.ID > from {
			ids = append(ids, r.ID)
		}
	}
	return ids
}

// undoPoint is the state before the newest reading.
func undoPoint(s *session.Session) (session.UndoPoint, bool) {
	if len(s.Readings) == 0 {
		return session.UndoPoint{}, false
	}
	last := s.Readings[len(s.Readings)-1]
	if u, ok := s.UndoPointOf(last.ID); ok {
		return u, true
	}
	// Sessions from v0.1.0 kept no undo points. A sweep changes nothing but
	// the phase, so it can still be redone.
	if last.Phase == PhaseBefore || (last.Phase == PhaseSweep && (s.Phase == PhaseSweep || s.Phase == PhaseDone)) {
		u := s.MarkUndo(last.ID)
		u.Phase, u.Cycle = last.Phase, last.Cycle
		return u, true
	}
	return session.UndoPoint{}, false
}

// Redo discards a reading so that it is the next step again.
func Redo(s *session.Session, id int) error {
	if !slices.Contains(Redoable(s), id) {
		return errors.New("that reading can't be redone any more")
	}
	u, _ := undoPoint(s)
	if err := s.Discard(id, u); err != nil {
		return err
	}
	s.Redoing = s.Phase
	return nil
}

// redoMessage replaces a reading step's message while redoing it. The usual
// one may say to keep the same pattern playing, which could be the wrong one.
func redoMessage(s *session.Session, p *patterns.Patch) string {
	msg := fmt.Sprintf("Let's redo this one. Make sure the TV is playing “%s”, wait for it to settle, then press Read.", p.File)
	changed := false
	for k, v := range s.Controls {
		changed = changed || v != s.Start.Controls[k]
	}
	switch {
	case !changed:
	case s.Phase == PhaseBefore:
		msg += " You have changed settings since the first measurements, so this one will show the TV as it is now."
	default:
		msg += " Leave the TV's settings as they are: the changes you entered still count."
	}
	return msg
}

const (
	assumedPeak  = 250.0 // nits an HDR TV reaches at least, until its peak is measured
	assumedWhite = 100.0 // the same for SDR
	sameReading  = 0.03  // readings this close may be of the same pattern
	sameFloor    = 0.01  // nits, the same near black
	minContrast  = 1.1   // patterns less different than this aren't compared
	darkLevel    = 10.0  // percent; steps from here up should never read black
	darkShare    = 0.02  // of the expected light, below which a reading counts as black
	minCompareY  = 0.2   // nits; below it a TV may show no difference
)

// PatternWarning says so when a new reading (not added yet) looks like the
// pattern of the reading before it was still playing. It is "" otherwise, also
// for patterns that can look the same, such as those above an HDR TV's peak.
func PatternWarning(s *session.Session, p patterns.Patch, c colorsci.XYZ) string {
	if want := roughXYZ(s, p); p.Level >= darkLevel && c.Y < darkShare*want.Y {
		return fmt.Sprintf("The %s reading is almost black (%.2f nits). Is “%s” playing, and is the meter on the pattern? If not, fix that and redo it. If so, just carry on.",
			p.Name, c.Y, p.File)
	}
	if len(s.Readings) == 0 {
		return ""
	}
	last := s.Readings[len(s.Readings)-1]
	prev := s.Patch(last.Level)
	if last.Color != "" {
		var ok bool
		if prev, ok = s.ColorPatch(last.Color); !ok {
			return ""
		}
	}
	want, wantPrev := roughXYZ(s, p), roughXYZ(s, prev)
	different := false
	for _, v := range [][2]float64{{want.X, wantPrev.X}, {want.Y, wantPrev.Y}, {want.Z, wantPrev.Z}} {
		lo, hi := math.Min(v[0], v[1]), math.Max(v[0], v[1])
		different = different || (hi >= minCompareY && hi > lo*minContrast)
	}
	if !different {
		return ""
	}
	// A step ends by going back to its best values, without another reading. So
	// compare with all of the readings of the pattern before, not only the last.
	same := false
	for i := len(s.Readings) - 1; i >= 0 && !same; i-- {
		r := s.Readings[i]
		if r.Level != last.Level || r.Color != last.Color {
			break
		}
		if same = alike(c.X, r.XYZ.X) && alike(c.Y, r.XYZ.Y) && alike(c.Z, r.XYZ.Z); same {
			last = r
		}
	}
	if !same {
		return ""
	}
	return fmt.Sprintf("The %s reading came out almost the same as the %s reading before it (%.2f and %.2f nits). Was the TV still playing “%s”? If so, redo it. If not, just carry on.",
		p.Name, prev.Name, c.Y, last.XYZ.Y, prev.File)
}

func alike(a, b float64) bool { return math.Abs(a-b) <= sameReading*math.Max(a, b)+sameFloor }

// roughXYZ is about what a TV shows for a patch, enough to tell patches apart.
func roughXYZ(s *session.Session, p patterns.Patch) colorsci.XYZ {
	white := measuredY(s, 100)
	var y float64
	if s.Setup.Format == patterns.HDR10 {
		if white <= 0 {
			white = assumedPeak
		}
		y = math.Min(colorsci.PQToNits(p.Signal), white)
	} else {
		if white <= 0 {
			white = assumedWhite
		}
		y = white * math.Pow(p.Signal, 2.4)
	}
	if p.Color != "" {
		return p.Rel.Scale(y)
	}
	return colorsci.D65(y)
}
