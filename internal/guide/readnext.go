package guide

import (
	"github.com/danvanton/easy-calibrate/internal/session"
)

// ReadsNext reports whether the step after the change of this one is a reading
// of the pattern that is playing already. Then one button can confirm the
// change and read. It is false for a monitor, which is read without a button.
func ReadsNext(s *session.Session, st Step) bool {
	if s.Setup.Monitor || len(s.Readings) == 0 || len(st.Changes) == 0 || st.Kind != "adjust" && st.Kind != "pick" {
		return false
	}
	view, err := s.Clone()
	if err != nil {
		return false
	}
	for _, c := range st.Changes {
		if st.Kind == "pick" {
			choice := c.Choice
			if choice == "" {
				choice = "another choice" // the user names it
			}
			_, err = view.AddChoice(c.Control, choice, true)
		} else {
			_, err = view.AddAdjustment(c.Control, c.To, true)
		}
		if err != nil {
			return false
		}
	}
	next, last := Next(view), s.Readings[len(s.Readings)-1]
	return next.Kind == "read" && next.Patch != nil && next.Patch.Level == last.Level && next.Patch.Color == last.Color
}
