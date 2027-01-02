package session

import (
	"errors"
	"maps"
	"slices"
)

// maxUndo is how many readings back the guidance can be taken. It keeps the
// session file small.
const maxUndo = 40

// UndoPoint is where the guidance stood just before a reading: everything
// that reading may have changed, apart from the lists that only grow, where
// the length is enough.
type UndoPoint struct {
	Reading     int                 `json:"reading"` // ID of the reading that followed
	Phase       string              `json:"phase"`
	Cycle       int                 `json:"cycle"`
	FinePoints  int                 `json:"finePoints,omitempty"`
	FineRound   int                 `json:"fineRound,omitempty"`
	SweepFrom   int                 `json:"sweepFrom,omitempty"`
	PrepFrom    int                 `json:"prepFrom,omitempty"`
	Noise       float64             `json:"noise"`
	Sensitivity map[string]float64  `json:"sensitivity,omitempty"`
	Response    map[string]Response `json:"response,omitempty"`
	Learned     map[int]bool        `json:"learned,omitempty"`
	Limits      map[string]Limit    `json:"limits,omitempty"`
	GainLevel   float64             `json:"gainLevel,omitempty"`
	Stops       map[string]string   `json:"stops,omitempty"`
	TouchUp     *TouchUp            `json:"touchUp,omitempty"`
	Cycles      int                 `json:"cycles"`
	Notes       int                 `json:"notes"`
	Adjustments int                 `json:"adjustments"`
}

// MarkUndo returns the current state as the point before a reading.
func (s *Session) MarkUndo(reading int) UndoPoint {
	return UndoPoint{
		Reading: reading, Phase: s.Phase, Cycle: s.Cycle,
		FinePoints: s.FinePoints, FineRound: s.FineRound, SweepFrom: s.SweepFrom, PrepFrom: s.PrepFrom, Noise: s.Noise,
		Sensitivity: maps.Clone(s.Sensitivity), Response: maps.Clone(s.Response),
		Learned: maps.Clone(s.Learned), Stops: maps.Clone(s.Stops),
		Limits: maps.Clone(s.Limits), GainLevel: s.GainLevel, TouchUp: s.TouchUp,
		Cycles: len(s.Cycles), Notes: len(s.Notes), Adjustments: len(s.Adjustments),
	}
}

// UndoPointOf returns the state before a reading, if it was kept.
func (s *Session) UndoPointOf(reading int) (UndoPoint, bool) {
	for _, u := range s.Undo {
		if u.Reading == reading {
			return u, true
		}
	}
	return UndoPoint{}, false
}

// Discard takes out a reading and puts the guidance back to u, the state
// before the newest reading. The reading is kept in Discarded, for the record.
//
// Menu changes entered since then are still set on the TV, so they stay: they
// become changes made just before the reading that is taken next.
func (s *Session) Discard(id int, u UndoPoint) error {
	i := slices.IndexFunc(s.Readings, func(r Reading) bool { return r.ID == id })
	if i < 0 {
		return errors.New("that reading isn't in this session")
	}
	s.Discarded = append(s.Discarded, s.Readings[i])
	s.Readings = slices.Delete(s.Readings, i, i+1)
	s.Undo = slices.DeleteFunc(s.Undo, func(p UndoPoint) bool { return p.Reading == id })

	s.Phase, s.Cycle = u.Phase, u.Cycle
	s.PrepFrom = u.PrepFrom
	s.FinePoints, s.FineRound, s.SweepFrom, s.Noise = u.FinePoints, u.FineRound, u.SweepFrom, u.Noise
	s.Sensitivity, s.Response = maps.Clone(u.Sensitivity), maps.Clone(u.Response)
	s.Learned, s.Stops = maps.Clone(u.Learned), maps.Clone(u.Stops)
	s.Limits, s.GainLevel = maps.Clone(u.Limits), u.GainLevel
	s.TouchUp = u.TouchUp
	s.fillMaps()
	s.Cycles, s.Notes = s.Cycles[:u.Cycles], s.Notes[:u.Notes]
	s.End = nil

	for i := range s.Adjustments {
		a := &s.Adjustments[i]
		since := i >= u.Adjustments
		if since {
			a.Phase, a.Cycle = u.Phase, u.Cycle
		}
		if a.ReadingAfter == id {
			a.ReadingAfter = 0
		}
		if since || a.ReadingBefore == id {
			a.ReadingBefore = 0
			if last := s.LastReading(a.Phase, a.Cycle); last != nil {
				a.ReadingBefore = last.ID
			}
		}
	}
	return nil
}
