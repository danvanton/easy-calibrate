package server

import (
	"math"
	"strings"
	"testing"

	"github.com/danvanton/easy-calibrate/internal/colorsci"
	"github.com/danvanton/easy-calibrate/internal/guide"
	"github.com/danvanton/easy-calibrate/internal/patterns"
	"github.com/danvanton/easy-calibrate/internal/session"
)

// gray is a reading at y nits with red off by the given percent.
func gray(y, red float64) colorsci.XYZ {
	return colorsci.RGBToXYZ([3]float64{y * (1 + red/100), y, y}, colorsci.Rec2020)
}

func addGray(s *session.Session, level float64, c colorsci.XYZ) {
	s.AddReading(session.Reading{Level: level, XYZ: c, Eval: guide.Evaluate(s, s.Patch(level), c)})
}

func TestStepGraphFillsInDuringTheSweeps(t *testing.T) {
	s := session.New(session.Setup{Format: patterns.HDR10, BeforeSweep: true}, "")
	guide.Begin(s)
	if BuildGraph(s) != nil {
		t.Fatal("graph before any reading")
	}
	addGray(s, 0, gray(0, 0))
	addGray(s, 10, gray(1.3, 0))
	g := BuildGraph(s).Steps
	if g.Phase != guide.PhaseBefore || len(g.Points) != 11 {
		t.Fatalf("%+v", g)
	}
	if p := g.Points[0]; p.Y == nil || p.Balance != nil {
		t.Errorf("black: %+v", p)
	}
	if p := g.Points[1]; p.Y == nil || p.Balance == nil || math.Abs(p.TargetY-0.33) > 0.01 {
		t.Errorf("10%%: %+v", p)
	}
	if p := g.Points[2]; p.Y != nil || p.TargetY <= 0 {
		t.Errorf("20%%, not read yet: %+v", p)
	}
	addGray(s, 100, gray(1000, 0))
	if p := BuildGraph(s).Steps.Points[10]; math.Abs(p.TargetY-1000) > 1 {
		t.Errorf("target above the TV's peak: %+v", p)
	}

	s.Phase = guide.PhaseSweep
	addGray(s, 10, gray(0.35, 0))
	g = BuildGraph(s).Steps
	if p := g.Points[1]; g.Phase != guide.PhaseSweep || *p.Y > 0.4 || p.BeforeY == nil || *p.BeforeY < 1.2 {
		t.Errorf("final sweep: %s %+v", g.Phase, p)
	}
	if p := g.Points[2]; p.Y != nil || p.BeforeY != nil {
		t.Errorf("20%%, never read: %+v", p)
	}
}

// The first real session: Red Gain went up three times and red didn't move.
func TestTryGraphShowsWhetherAChangeHelped(t *testing.T) {
	s := session.New(session.Setup{Format: patterns.HDR10}, "")
	s.Phase = guide.PhaseWhite
	addGray(s, 100, gray(1000, 0))
	s.Phase = guide.PhaseGain
	adjust := func(control string, v float64) {
		t.Helper()
		if _, err := s.AddAdjustment(control, v, true); err != nil {
			t.Fatal(err)
		}
	}
	addGray(s, 80, gray(1000, -5))
	if g := BuildGraph(s).Tries; g == nil || len(g.Tries) != 1 || g.Result != "" || g.Name != "80% gray" {
		t.Fatalf("first try: %+v", g)
	}
	adjust("Red Gain", 9)
	adjust("Red Gain", 10) // a corrected typo is still one change
	addGray(s, 80, gray(1000, -5.05))
	g := BuildGraph(s).Tries
	if g.Result != "same" || len(g.Tries[1].Changes) != 1 || !strings.Contains(g.Message, "Red Gain 0 → 10: red went from ") {
		t.Fatalf("no response: %+v", g)
	}
	adjust("Red Gain", 14)
	addGray(s, 80, gray(1000, -1))
	if g := BuildGraph(s).Tries; g.Result != "better" {
		t.Fatalf("improvement: %+v", g)
	}
	adjust("Red Gain", 30)
	addGray(s, 80, gray(1000, 9))
	if g := BuildGraph(s).Tries; g.Result != "worse" || len(g.Tries) != 4 {
		t.Fatalf("overshoot: %+v", g)
	}
	// Red Gain turns out to have stayed at 14.
	if err := s.Correct("Red Gain", 14); err != nil {
		t.Fatal(err)
	}
	if g := BuildGraph(s).Tries; g.Result != "" || len(g.Tries[3].Changes) != 0 {
		t.Fatalf("corrected to no change: %+v", g)
	}
	// It stays up when the guidance moves on, until the next patch is read.
	s.Phase = guide.PhaseOffset
	if g := BuildGraph(s).Tries; g == nil || g.Name != "80% gray" {
		t.Fatalf("after moving on: %+v", g)
	}
	addGray(s, 20, gray(4, 0))
	if g := BuildGraph(s).Tries; g.Name != "20% gray" || len(g.Tries) != 1 {
		t.Fatalf("next patch: %+v", g)
	}
}
