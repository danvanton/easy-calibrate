package guide

import (
	"strings"
	"testing"

	"github.com/danvanton/easy-calibrate/internal/colorsci"
	"github.com/danvanton/easy-calibrate/internal/patterns"
	"github.com/danvanton/easy-calibrate/internal/session"
)

// finished is a session at the end of its final measurement, with readings
// from a Hisense 55U8H in SDR (2027-01-01): red was set to 1.6, and had
// drifted to 3.3 once the other colors were adjusted.
func finished(t *testing.T) (*session.Session, func(Step, colorsci.XYZ)) {
	t.Helper()
	s := session.New(session.Setup{TV: "Some TV", Format: patterns.SDR, Color: true, Level: session.Thorough}, "")
	read := func(st Step, x colorsci.XYZ) {
		s.AddReading(session.Reading{Phase: st.Phase, Cycle: st.Cycle, Level: st.Patch.Level, Color: st.Patch.Color, XYZ: x, Eval: Evaluate(s, *st.Patch, x)})
	}
	white := colorsci.XYZ{X: 360.6, Y: 395.6, Z: 433.1}
	s.AddReading(session.Reading{Phase: PhaseWhite, Cycle: 1, Level: 100, XYZ: white})
	tuned := map[string]colorsci.XYZ{
		"White": {X: 190.6, Y: 200.8, Z: 217.2}, "Red": {X: 84.13, Y: 40.86, Z: 3.001}, "Yellow": {X: 153.7, Y: 185.7, Z: 25.6},
		"Green": {X: 71.28, Y: 144.9, Z: 21.6}, "Cyan": {X: 109.2, Y: 159.1, Z: 219}, "Blue": {X: 41.27, Y: 16.01, Z: 206.3}, "Magenta": {X: 110.9, Y: 49.91, Z: 195.5},
	}
	for _, p := range s.ColorPlan() {
		p := p
		read(Step{Phase: ColorPhase(p.Color), Cycle: 1, Patch: &p}, tuned[p.Color])
		s.Stops[ColorPhase(p.Color)+"/1"] = StopPass
	}
	s.Response["Red Brightness"] = session.Response{L: 2.5336, C: 2.6335, H: -0.0976}
	s.Controls["Red Brightness"] = 3
	s.Phase, s.Cycle = PhaseSweep, 1
	tuned["Red"] = colorsci.XYZ{X: 72.45, Y: 35.75, Z: 3.464}
	for s.Phase == PhaseSweep {
		st := Next(s)
		switch {
		case st.Kind != "read":
		case st.Patch.Color != "":
			read(st, tuned[st.Patch.Color])
		default:
			read(st, white.Scale(colorsci.PowerGamma(st.Patch.Signal, 2.2, 1, 0)))
		}
	}
	return s, read
}

func TestTouchUp(t *testing.T) {
	s, read := finished(t)
	st := Next(s)
	if st.Kind != "choose" || st.Phase != PhaseTouchAsk || st.Title != "Touch up red?" || !strings.Contains(st.Message, "Red was at 1.6 when you set it, and is at 3.3 now.") {
		t.Fatalf("%+v", st)
	}
	if err := ChooseTouchUp(s, true); err != nil {
		t.Fatal(err)
	}
	// Once to start from, one change, and once to check it.
	red := []colorsci.XYZ{{X: 72.45, Y: 35.75, Z: 3.464}, {X: 83.3, Y: 40.9, Z: 3.5}}
	changes := 0
	for st = Next(s); st.Phase == ColorPhase("Red"); st = Next(s) {
		if st.Kind == "read" {
			if len(red) == 0 {
				t.Fatal("still reading red")
			}
			read(st, red[0])
			red = red[1:]
			continue
		}
		c := st.Changes[0]
		if changes++; changes > 1 || c.Control != "Red Brightness" || c.From != 3 || c.To != 4 {
			t.Fatalf("change %d: %s", changes, c.Text)
		}
		if _, err := s.AddAdjustment(c.Control, c.To, true); err != nil {
			t.Fatal(err)
		}
	}
	// Then only the colors, also if one is redone.
	var got []string
	redone := false
	for ; st.Kind == "read"; st = Next(s) {
		if st.Phase != PhaseSweep || len(got) > 10 {
			t.Fatalf("%+v after %v", st, got)
		}
		got = append(got, st.Patch.Color)
		x := st.Patch.Rel.Scale(200)
		if st.Patch.Color == "Red" {
			x = colorsci.XYZ{X: 60, Y: 29, Z: 3.5} // worse again, but it was asked once
		}
		read(st, x)
		if len(got) == 3 && !redone {
			redone = true
			if ids := Redoable(s); len(ids) != 3 {
				t.Errorf("%d readings can be redone, want 3", len(ids))
			}
			if err := Redo(s, s.LastID()); err != nil {
				t.Fatal(err)
			}
		}
	}
	if want := "Red Green Blue Blue Cyan Magenta Yellow"; strings.Join(got, " ") != want {
		t.Errorf("measured %v, want %s", got, want)
	}
	if st.Kind != "done" {
		t.Errorf("%+v", st)
	}
}

func TestTouchUpDeclinedOrUnchanged(t *testing.T) {
	s, _ := finished(t)
	if err := ChooseTouchUp(s, false); err != nil {
		t.Fatal(err)
	}
	if st := Next(s); st.Kind != "done" {
		t.Errorf("%+v", st)
	}
	// Leaving red as it is changes nothing, so nothing is measured again.
	s, _ = finished(t)
	if err := ChooseTouchUp(s, true); err != nil {
		t.Fatal(err)
	}
	Next(s)
	if err := Skip(s, s.Phase, false); err != nil {
		t.Fatal(err)
	}
	if st := Next(s); st.Kind != "done" {
		t.Errorf("%+v", st)
	}
	// Redoing the last reading takes the question back.
	s, read := finished(t)
	if err := Redo(s, s.LastID()); err != nil {
		t.Fatal(err)
	}
	st := Next(s)
	if s.TouchUp != nil || st.Kind != "read" {
		t.Fatalf("%+v", st)
	}
	read(st, colorsci.XYZ{X: 153.7, Y: 185.7, Z: 25.6})
	if st := Next(s); st.Phase != PhaseTouchAsk {
		t.Errorf("%+v", st)
	}
}
