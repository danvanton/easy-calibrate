package guide

import (
	"strings"

	"github.com/danvanton/easy-calibrate/internal/session"
	"github.com/danvanton/easy-calibrate/internal/tvs"
)

// Where says where in the TV's menus a step's controls are.
type Where struct {
	TV     string            `json:"tv"`
	Open   string            `json:"open"`
	Path   []string          `json:"path"`             // names documented for this TV
	Likely []string          `json:"likely,omitempty"` // names that may differ
	Pick   map[string]string `json:"pick,omitempty"`   // what to do there, per control
	Note   string            `json:"note,omitempty"`
}

// where returns the menu directions for a step, or nil when the TV has no
// profile or the step needs no menu.
func where(s *session.Session, st Step) *Where {
	if st.Kind != "adjust" && st.Kind != "choose" && st.Kind != "enter" && st.Kind != "pick" && st.Kind != "prep" {
		return nil
	}
	if st.Phase == PhaseTouchAsk {
		return nil
	}
	tv := tvs.Find(s.Setup.TV)
	if tv == nil {
		return nil
	}
	if IsPrep(st.Phase) && st.Phase != prepWB {
		for _, set := range tv.Setup {
			if set.Name == prepSetting[st.Phase] {
				return &Where{TV: tv.Name, Open: tv.Open, Path: set.Path, Note: set.Note}
			}
		}
		return nil
	}
	key, controls := tvs.WhiteBalance2, session.WhiteBalanceControls
	if st.Phase == PhaseGamma {
		key, controls = tvs.Gamma, st.Controls
	} else if s.Setup.Monitor && st.Phase == PhaseGain {
		controls = st.Controls
	} else if isLevels(st.Phase) {
		key, controls = tvs.Picture, st.Controls
	} else if _, ok := phaseColor(st.Phase); ok {
		key, controls = tvs.ColorTuner, st.Controls
	} else if _, ok := phaseLevel(st.Phase); ok || isFinder(st.Phase) {
		key, controls = finePlace(s.FinePoints), st.Controls
	} else if st.Kind == "choose" {
		key, controls = finePlace(tv.FinePoints), nil
	}
	place, ok := tv.Places[key]
	if !ok {
		return nil
	}
	w := &Where{TV: tv.Name, Open: tv.Open, Path: place.Path, Likely: place.Likely}
	if st.Kind == "adjust" || st.Kind == "pick" {
		level := 0.0
		if _, ok := phaseLevel(st.Phase); ok {
			level = controlLevel(st.Controls[0])
		}
		if r := place.NoteLevels; r == nil || (level >= r[0] && level <= r[1]) {
			w.Note = place.Note
		}
	}
	if st.Kind == "prep" {
		return w // it only asks what the values are
	}
	for _, c := range controls {
		// "Red Gain", "Cyan Hue" or "Blue 35%".
		color, part, _ := strings.Cut(c, " ")
		if w.Pick == nil {
			w.Pick = map[string]string{}
		}
		w.Pick[c] = place.Fill(color, part, strings.TrimSuffix(part, "%"))
	}
	return w
}

func finePlace(points int) string {
	switch points {
	case 10:
		return tvs.WhiteBalance10
	case 20:
		return tvs.WhiteBalance20
	}
	return ""
}

// skipWhiteBalance leaves the 2-point white balance as it is now, for a TV or
// picture mode where the controls can't be found or are locked.
func skipWhiteBalance(s *session.Session) {
	s.Stops[stopKey(s)] = StopSkipped
	offerFine(s)
}

func whiteBalanceSkipped(s *session.Session) bool {
	for k, v := range s.Stops {
		phase, _, _ := strings.Cut(k, "/")
		if v == StopSkipped && isWhiteBalance(phase) {
			return true
		}
	}
	return false
}

func isWhiteBalance(phase string) bool {
	return phase == PhaseGain || phase == PhaseOffset || phase == PhaseBest
}
