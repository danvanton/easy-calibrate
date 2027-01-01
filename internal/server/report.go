package server

import (
	"math"
	"slices"

	"github.com/danvanton/easy-calibrate/internal/guide"
	"github.com/danvanton/easy-calibrate/internal/patterns"
	"github.com/danvanton/easy-calibrate/internal/session"
)

// ReportRow is one gray step, before and after.
type ReportRow struct {
	Level  float64       `json:"level"`
	Name   string        `json:"name"`
	File   string        `json:"file"`
	Before *session.Eval `json:"before,omitempty"`
	After  *session.Eval `json:"after,omitempty"`
	Scored bool          `json:"scored"` // black and the color set's white are shown but not scored
	Color  string        `json:"color,omitempty"`
	Note   string        `json:"note,omitempty"` // what the score doesn't show
}

// Summary is the one-glance score of a sweep.
type Summary struct {
	Count  int     `json:"count"`
	Passed int     `json:"passed"`
	AvgDE  float64 `json:"avgDE"`
	MaxDE  float64 `json:"maxDE"`
}

// Report compares the before and final sweeps.
type Report struct {
	Rows   []ReportRow `json:"rows"`
	Before *Summary    `json:"before,omitempty"`
	After  *Summary    `json:"after,omitempty"`
	// The same for the color patches, when colors were measured.
	ColorRows   []ReportRow          `json:"colorRows,omitempty"`
	ColorBefore *Summary             `json:"colorBefore,omitempty"`
	ColorAfter  *Summary             `json:"colorAfter,omitempty"`
	PassDE      float64              `json:"passDE"`
	Start       session.Snapshot     `json:"start"`
	End         *session.Snapshot    `json:"end,omitempty"`
	Adjustments []session.Adjustment `json:"adjustments"`
	Notes       []string             `json:"notes"`
	Advice      []string             `json:"advice,omitempty"` // what the white balance can't fix
}

// BuildReport recomputes every evaluation from the raw XYZ with the whole
// session's data (measured white and black are only known after the sweep).
func BuildReport(s *session.Session) Report {
	rep := Report{PassDE: s.Setup.PassDE, Start: s.Start, End: s.End, Adjustments: s.Adjustments, Notes: s.Notes}
	rep.Rows, rep.Before, rep.After = reportRows(s, s.Plan())
	rep.Advice = guide.ReportAdvice(s, final(rep.Rows))
	if s.Setup.Monitor {
		rep.Notes = slices.Clone(rep.Notes) // the session's own
	}
	for _, texts := range [][]string{rep.Advice, rep.Notes} {
		for i := range texts {
			texts[i] = guide.Words(s, texts[i])
		}
	}
	if s.Setup.Color {
		rep.ColorRows, rep.ColorBefore, rep.ColorAfter = reportRows(s, s.ColorPlan())
	}
	return rep
}

func reportRows(s *session.Session, plan []patterns.Patch) (rows []ReportRow, before, after *Summary) {
	latest := func(phase string, p patterns.Patch) *session.Eval {
		for i := len(s.Readings) - 1; i >= 0; i-- {
			r := s.Readings[i]
			if r.Phase == phase && r.Color == p.Color && math.Abs(r.Level-p.Level) < 0.01 {
				e := evalWith(s, phase, p, r)
				return &e
			}
		}
		return nil
	}
	before, after = &Summary{}, &Summary{}
	for _, p := range plan {
		row := ReportRow{Level: p.Level, Name: p.Name, File: p.File, Color: p.Color,
			Scored: p.Level > 0 && p.Color != patterns.ColorWhite,
			Before: latest(guide.PhaseBefore, p), After: latest(guide.PhaseSweep, p)}
		if e := latestOf(row); row.Scored && p.Color == "" && e != nil {
			row.Note = guide.TintNote(*e, s.Setup.PassDE)
		}
		if row.Scored {
			add(before, row.Before, s.Setup.PassDE)
			add(after, row.After, s.Setup.PassDE)
		}
		rows = append(rows, row)
	}
	return rows, finishSummary(before), finishSummary(after)
}

// latestOf is a step's final reading, or the first one if there is no other.
func latestOf(r ReportRow) *session.Eval {
	if r.After != nil {
		return r.After
	}
	return r.Before
}

// final is the final sweep by gray level.
func final(rows []ReportRow) map[float64]session.Eval {
	out := map[float64]session.Eval{}
	for _, r := range rows {
		if r.After != nil {
			out[r.Level] = *r.After
		}
	}
	return out
}

func finishSummary(sum *Summary) *Summary {
	if sum.Count == 0 {
		return nil
	}
	sum.AvgDE /= float64(sum.Count)
	return sum
}

// evalWith evaluates a reading against targets from the same sweep, so the
// before sweep's targets use the before white and black.
func evalWith(s *session.Session, phase string, p patterns.Patch, r session.Reading) session.Eval {
	view := *s
	var rs []session.Reading
	for _, x := range s.Readings {
		if x.Phase == phase {
			rs = append(rs, x)
		}
	}
	view.Readings = rs
	return guide.Evaluate(&view, p, r.XYZ)
}

func add(sum *Summary, e *session.Eval, pass float64) {
	if e == nil {
		return
	}
	sum.Count++
	sum.AvgDE += e.DE
	sum.MaxDE = math.Max(sum.MaxDE, e.DE)
	if e.DE < pass {
		sum.Passed++
	}
}
