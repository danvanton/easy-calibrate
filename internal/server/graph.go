package server

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/danvanton/easy-calibrate/internal/colorsci"
	"github.com/danvanton/easy-calibrate/internal/guide"
	"github.com/danvanton/easy-calibrate/internal/session"
)

// Graph is what the live graphs show, worked out again after every reading.
type Graph struct {
	Steps *StepGraph `json:"steps,omitempty"`
	Tries *TryGraph  `json:"tries,omitempty"`
}

// StepGraph is one sweep of the gray steps, as far as it has got.
type StepGraph struct {
	Phase  string      `json:"phase"` // before or sweep
	Points []StepPoint `json:"points"`
}

// StepPoint is one gray step. Y and Balance are nil until it has been read.
type StepPoint struct {
	Level   float64           `json:"level"`
	TargetY float64           `json:"targetY"` // nits, 0 if not known yet
	Y       *float64          `json:"y,omitempty"`
	Balance *colorsci.Balance `json:"balance,omitempty"` // not for black, which has no color to speak of
	BeforeY *float64          `json:"beforeY,omitempty"` // final sweep only: the same step before adjusting
}

// TryGraph is the readings of one patch while its controls are adjusted.
type TryGraph struct {
	Name    string  `json:"name"` // "80% gray" or "Red"
	Color   bool    `json:"color"`
	PassDE  float64 `json:"passDE"`
	Tries   []Try   `json:"tries"`
	Result  string  `json:"result,omitempty"`  // better, worse or same, for the newest change
	Message string  `json:"message,omitempty"` // the same in words
}

// Try is one reading and the menu changes made just before it.
type Try struct {
	DE      float64           `json:"de"`
	Balance *colorsci.Balance `json:"balance,omitempty"`
	Changes []Delta           `json:"changes,omitempty"`
}

// Delta is one control's change between two readings.
type Delta struct {
	Control string  `json:"control"`
	From    float64 `json:"from"`
	To      float64 `json:"to"`
}

// mergeDelta adds a logged change. Several to the same control (a corrected
// typo, say) count as one.
func mergeDelta(ds []Delta, a session.Adjustment) []Delta {
	for i := range ds {
		if ds[i].Control == a.Control {
			ds[i].To = a.After
			return ds
		}
	}
	return append(ds, Delta{a.Control, a.Before, a.After})
}

// BuildGraph works out the live graphs. It returns nil before the first
// reading that has something to show.
func BuildGraph(s *session.Session) *Graph {
	g := &Graph{Steps: stepGraph(s), Tries: tryGraph(s)}
	if g.Steps == nil && g.Tries == nil {
		return nil
	}
	return g
}

func stepGraph(s *session.Session) *StepGraph {
	before, after := map[float64]session.Reading{}, map[float64]session.Reading{}
	for _, r := range s.Readings {
		switch {
		case r.Color != "":
		case r.Phase == guide.PhaseBefore:
			before[r.Level] = r
		case r.Phase == guide.PhaseSweep && r.ID > s.SweepFrom:
			after[r.Level] = r
		}
	}
	g := &StepGraph{Phase: guide.PhaseSweep}
	now, view := after, s
	if len(after) == 0 {
		if len(before) == 0 {
			return nil
		}
		// Targets come from the same sweep, as in the report.
		g.Phase, now, view = guide.PhaseBefore, before, onlyPhase(s, guide.PhaseBefore)
	}
	for _, p := range s.Plan() {
		pt := StepPoint{Level: p.Level, TargetY: guide.TargetY(view, p)}
		if r, ok := now[p.Level]; ok {
			y := r.XYZ.Y
			pt.Y = &y
			if p.Level > 0 && y > 0 {
				b := colorsci.RGBBalance(r.XYZ, guide.Gamut(s))
				pt.Balance = &b
			}
		}
		if r, ok := before[p.Level]; ok && g.Phase == guide.PhaseSweep {
			y := r.XYZ.Y
			pt.BeforeY = &y
		}
		g.Points = append(g.Points, pt)
	}
	return g
}

// tryGraph covers the adjusting round of the newest reading, so the outcome of
// the last change stays up until the next patch has been read.
func tryGraph(s *session.Session) *TryGraph {
	if len(s.Readings) == 0 {
		return nil
	}
	last := s.Readings[len(s.Readings)-1]
	kind, _, _ := strings.Cut(last.Phase, ":")
	if kind != guide.PhaseGain && kind != guide.PhaseOffset && kind != "fine" && kind != "color" {
		return nil
	}
	g := &TryGraph{Name: num(last.Level) + "% gray", Color: last.Color != "", PassDE: s.Setup.PassDE}
	if g.Color {
		g.Name = last.Color
	}
	adjs := s.PhaseAdjustments(last.Phase, last.Cycle)
	for _, r := range s.PhaseReadings(last.Phase, last.Cycle) {
		t := Try{DE: r.Eval.DE}
		if !g.Color {
			b := r.Eval.Balance
			t.Balance = &b
		}
		for _, a := range adjs {
			if a.ReadingAfter == r.ID {
				t.Changes = mergeDelta(t.Changes, a)
			}
		}
		// A correction can show that nothing was changed after all.
		t.Changes = slices.DeleteFunc(t.Changes, func(d Delta) bool { return d.From == d.To })
		g.Tries = append(g.Tries, t)
	}
	if n := len(g.Tries); n > 1 && len(g.Tries[n-1].Changes) > 0 {
		g.Result, g.Message = describeTry(g.Tries[n-2], g.Tries[n-1], s.Noise)
	}
	return g
}

// describeTry says what the newest change did. Error changes too small to
// matter, or to tell from the meter's own noise, count as no difference.
func describeTry(was, is Try, noise float64) (result, message string) {
	var changes, moves []string
	seen := map[int]bool{}
	for _, c := range is.Changes {
		changes = append(changes, fmt.Sprintf("%s %s → %s", c.Control, num(c.From), num(c.To)))
		word, _, _ := strings.Cut(strings.ToLower(c.Control), " ")
		ch := slices.Index([]string{"red", "green", "blue"}, word)
		if was.Balance == nil || is.Balance == nil || ch < 0 || seen[ch] {
			continue
		}
		seen[ch] = true
		a := [3]float64{was.Balance.R, was.Balance.G, was.Balance.B}[ch]
		b := [3]float64{is.Balance.R, is.Balance.G, is.Balance.B}[ch]
		moves = append(moves, fmt.Sprintf("%s went from %.1f%% to %.1f%%", [3]string{"red", "green", "blue"}[ch], a, b))
	}
	moves = append(moves, fmt.Sprintf("the error went from %.1f to %.1f", was.DE, is.DE))
	verdict := "That made no real difference."
	result = "same"
	if d := was.DE - is.DE; math.Abs(d) >= math.Max(guide.MinGain, noise) {
		result, verdict = "better", "That helped."
		if d < 0 {
			result, verdict = "worse", "That made it worse."
		}
	}
	text := strings.Join(moves, ", ")
	return result, fmt.Sprintf("%s: %s. %s", strings.Join(changes, ", "), text, verdict)
}

// onlyPhase is the session with the readings of one phase.
func onlyPhase(s *session.Session, phase string) *session.Session {
	view := *s
	view.Readings = nil
	for _, r := range s.Readings {
		if r.Phase == phase {
			view.Readings = append(view.Readings, r)
		}
	}
	return &view
}

func num(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
