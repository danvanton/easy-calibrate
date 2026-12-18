package server

import (
	"math"

	"github.com/danvanton/easy-calibrate/internal/guide"
	"github.com/danvanton/easy-calibrate/internal/session"
)

// ReportRow is one gray step, before and after.
type ReportRow struct {
	Level  float64       `json:"level"`
	Name   string        `json:"name"`
	File   string        `json:"file"`
	Before *session.Eval `json:"before,omitempty"`
	After  *session.Eval `json:"after,omitempty"`
	Scored bool          `json:"scored"` // black is shown but not scored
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
	Rows        []ReportRow          `json:"rows"`
	Before      *Summary             `json:"before,omitempty"`
	After       *Summary             `json:"after,omitempty"`
	PassDE      float64              `json:"passDE"`
	Start       session.Snapshot     `json:"start"`
	End         *session.Snapshot    `json:"end,omitempty"`
	Adjustments []session.Adjustment `json:"adjustments"`
	Notes       []string             `json:"notes"`
}

// BuildReport recomputes every evaluation from the raw XYZ with the whole
// session's data (measured white and black are only known after the sweep).
func BuildReport(s *session.Session) Report {
	rep := Report{PassDE: s.Setup.PassDE, Start: s.Start, End: s.End, Adjustments: s.Adjustments, Notes: s.Notes}
	latest := func(phase string, level float64) *session.Eval {
		for i := len(s.Readings) - 1; i >= 0; i-- {
			r := s.Readings[i]
			if r.Phase == phase && math.Abs(r.Level-level) < 0.01 {
				e := evalWith(s, phase, r)
				return &e
			}
		}
		return nil
	}
	var before, after Summary
	for _, p := range s.Plan() {
		row := ReportRow{Level: p.Level, Name: p.Name, File: p.File, Scored: p.Level > 0,
			Before: latest(guide.PhaseBefore, p.Level), After: latest(guide.PhaseSweep, p.Level)}
		if row.Scored {
			add(&before, row.Before, s.Setup.PassDE)
			add(&after, row.After, s.Setup.PassDE)
		}
		rep.Rows = append(rep.Rows, row)
	}
	if before.Count > 0 {
		before.AvgDE /= float64(before.Count)
		rep.Before = &before
	}
	if after.Count > 0 {
		after.AvgDE /= float64(after.Count)
		rep.After = &after
	}
	return rep
}

// evalWith evaluates a reading against targets from the same sweep, so the
// before sweep's targets use the before white and black.
func evalWith(s *session.Session, phase string, r session.Reading) session.Eval {
	view := *s
	var rs []session.Reading
	for _, x := range s.Readings {
		if x.Phase == phase {
			rs = append(rs, x)
		}
	}
	view.Readings = rs
	return guide.Evaluate(&view, r.Level, r.XYZ)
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
