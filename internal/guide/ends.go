package guide

import (
	"errors"
	"fmt"

	"github.com/danvanton/easy-calibrate/internal/session"
)

// StopsAt records that the TV's menu doesn't let a control go as far as the
// app just asked. value is where it stops, which is also what it is set to
// now. It returns whether that is a change that still has to be logged.
func StopsAt(s *session.Session, control string, value float64) (changed bool, err error) {
	view, err := s.Clone()
	if err != nil {
		return false, err
	}
	control = s.ControlName(control)
	st := Next(view)
	if st.Kind == "adjust" && !isFinder(st.Phase) {
		for _, c := range st.Changes {
			if c.Control != control || c.Choice != "" {
				continue
			}
			up := c.To > c.From
			if up && (value < c.From || value >= c.To) || !up && (value > c.From || value <= c.To) {
				return false, fmt.Errorf("the app has %s at %s and asked for %s, so the end should be between those. If the TV shows something else, press “It says something else”", control, fmtNum(c.From), fmtNum(c.To))
			}
			s.SetEnd(control, value, up)
			return value != c.From, nil
		}
	}
	return false, errors.New("the app has already moved on from that step")
}
