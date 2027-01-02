package session

import (
	"log"
	"path/filepath"
	"slices"
	"strings"
)

// Some controls stop before the value the app would like, such as a color
// tuner's Brightness at -10. Ends keeps what the user said about that. It is a
// fact about the TV's menu, so a redo doesn't take it back, and the next
// session for the same TV starts with it.

// EndMove is a control that is still to be set to its end, because the user
// said that it stops there. Saying that isn't setting it.
type EndMove struct {
	Control  string   `json:"control"`
	To       float64  `json:"to"`
	Wanted   float64  `json:"wanted"` // what the app had asked for
	Phase    string   `json:"phase"`
	Cycle    int      `json:"cycle"`
	Reading  int      `json:"reading"` // the newest at the time
	Level    float64  `json:"level"`   // the pattern that is up
	Color    string   `json:"color,omitempty"`
	Controls []string `json:"controls"`
	Find     string   `json:"find,omitempty"`
}

// EndName is where the ends of a control are kept. The same control of other
// colors, or at other gray levels, goes as far.
func EndName(control string) string {
	color, part, ok := strings.Cut(control, " ")
	switch {
	case !ok && slices.Contains([]string{"Red", "Green", "Blue"}, control):
		return "RGB"
	case !ok:
		return control
	case strings.HasSuffix(part, "%"):
		return "Multi-point"
	case slices.Contains([]string{"Hue", "Saturation", "Brightness"}, part):
		return "Color " + part
	case slices.Contains([]string{"Red", "Green", "Blue"}, color):
		return part
	}
	return control
}

// SetEnd notes that a control goes no further than value, upward or downward.
func (s *Session) SetEnd(control string, value float64, up bool) {
	if s.Ends == nil {
		s.Ends = map[string]Limit{}
	}
	name := EndName(control)
	l := s.Ends[name]
	if up {
		l.Up = &value
	} else {
		l.Down = &value
	}
	s.Ends[name] = l
}

// reached takes back an end that a control turned out to go beyond.
func (s *Session) reached(control string, value float64) {
	name := EndName(control)
	l, ok := s.Ends[name]
	if !ok {
		return
	}
	if l.Up != nil && value > *l.Up {
		l.Up = nil
	}
	if l.Down != nil && value < *l.Down {
		l.Down = nil
	}
	s.Ends[name] = l
}

// EndsOf is what the newest session in dir for the same TV knew about where
// its controls stop.
func EndsOf(dir string, setup Setup) map[string]Limit {
	tv := strings.TrimSpace(setup.TV)
	if dir == "" || tv == "" {
		return nil
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.json")) // in the order of their dates
	for _, f := range slices.Backward(files) {
		old, err := Load(f)
		if err != nil {
			log.Printf("looking for the ends of the controls: %v", err)
			continue
		}
		if len(old.Ends) > 0 && old.Setup.Monitor == setup.Monitor && strings.EqualFold(strings.TrimSpace(old.Setup.TV), tv) {
			return old.Ends
		}
	}
	return nil
}
