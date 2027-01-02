package guide

import (
	"errors"
	"fmt"

	"github.com/danvanton/easy-calibrate/internal/session"
)

// StopsAt records that the TV's menu doesn't let a control go as far as the
// app just asked. value is where it stops. Unless it is there already, the
// next step is to set it to that: saying where it stops isn't a change, and
// the first user who was asked for it had left the TV where it was.
func StopsAt(s *session.Session, control string, value float64) error {
	view, err := s.Clone()
	if err != nil {
		return err
	}
	control = s.ControlName(control)
	st := Next(view)
	if st.Kind == "adjust" && !isFinder(st.Phase) && !st.AtEnd {
		for _, c := range st.Changes {
			if c.Control != control || c.Choice != "" {
				continue
			}
			up := c.To > c.From
			if up && (value < c.From || value >= c.To) || !up && (value > c.From || value <= c.To) {
				return fmt.Errorf("the app has %s at %s and asked for %s, so the end should be between those. If the TV shows something else, press “It says something else”", control, fmtNum(c.From), fmtNum(c.To))
			}
			s.SetEnd(control, value, up)
			if value != c.From {
				s.ToEnd = &session.EndMove{Control: control, To: value, Wanted: c.To, Phase: st.Phase, Cycle: st.Cycle, Reading: s.LastID(), Controls: st.Controls, Find: st.Find}
				if st.Patch != nil {
					s.ToEnd.Level, s.ToEnd.Color = st.Patch.Level, st.Patch.Color
				}
			}
			return nil
		}
	}
	return errors.New("the app has already moved on from that step")
}

// endStep asks to set a control to its end, if that is still to be done.
func endStep(s *session.Session) (Step, bool) {
	m := s.ToEnd
	if m == nil {
		return Step{}, false
	}
	if m.Phase != s.Phase || m.Cycle != s.Cycle || m.Reading != s.LastID() || s.Stops[stopKey(s)] != "" {
		s.ToEnd = nil // read, redone or skipped meanwhile
		return Step{}, false
	}
	p := s.Patch(m.Level)
	if m.Color != "" {
		p, _ = s.ColorPatch(m.Color)
	}
	return Step{Kind: "adjust", Phase: m.Phase, Cycle: m.Cycle, Patch: &p, Title: "Set " + m.Control + " to its end", AtEnd: true,
		Controls: m.Controls, Find: m.Find,
		Message: fmt.Sprintf("Noted: %s stops at %s on your TV. Now set it to that. The app reads again once you have.", m.Control, fmtNum(m.To)),
		Changes: []Suggestion{newSuggestion(m.Control, s.Controls[m.Control], m.To, fmt.Sprintf("The app wanted %s, and this is as close as the TV gets.", fmtNum(m.Wanted)))}}, true
}
