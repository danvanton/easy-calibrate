package guide

import (
	"context"
	"strings"
	"testing"

	"github.com/danvanton/easy-calibrate/internal/colorsci"
	"github.com/danvanton/easy-calibrate/internal/meter"
	"github.com/danvanton/easy-calibrate/internal/patterns"
	"github.com/danvanton/easy-calibrate/internal/session"
)

// calibrateColors walks through the colors of a TV whose color tuner stops at
// -10 and 10. It returns how often the user had to say so.
func calibrateColors(t *testing.T, s *session.Session, tv *meter.SimTV) int {
	t.Helper()
	m := &meter.SimMeter{TV: tv}
	s.Phase = ColorPhase(patterns.ColorWhite)
	said := 0
	for range 400 {
		st := Next(s)
		if _, color := phaseColor(st.Phase); !color {
			return said
		}
		switch st.Kind {
		case "read":
			tv.ShowColor(st.Patch.Signal, st.Patch.Color, st.Patch.Rel)
			r, err := m.Read(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			s.AddReading(session.Reading{Phase: st.Phase, Cycle: st.Cycle, Level: st.Patch.Level, Color: st.Patch.Color, XYZ: r.XYZ, Eval: Evaluate(s, *st.Patch, r.XYZ)})
		case "adjust":
			for _, c := range st.Changes {
				to := max(-10, min(10, c.To))
				if to != c.To {
					said++
					if err := StopsAt(s, c.Control, to); err != nil {
						t.Fatal(err)
					}
					break // the next step says what to do
				}
				tv.Adjust(c.Control, to-c.From)
				if _, err := s.AddAdjustment(c.Control, to, to == c.To); err != nil {
					t.Fatal(err)
				}
			}
		default:
			t.Fatalf("%+v", st)
		}
	}
	t.Fatal("never ends")
	return 0
}

// Red is much too bright, as on the Hisense that was calibrated first, and
// the color tuner's Brightness can't fix that alone.
func TestColorTunerEnds(t *testing.T) {
	for _, name := range []string{"Hisense 55U8H", "Some other TV"} {
		tv := meter.NewSimTV(true)
		tv.ColorErr = map[string]colorsci.LCh{"Red": {L: 9, H: -4}, "Blue": {L: 8}}
		s := session.New(session.Setup{TV: name, Format: patterns.HDR10, Color: true}, "")
		said := calibrateColors(t, s, tv)
		// The app knows it of the U8H. Otherwise one answer is enough for all colors.
		if want := map[bool]int{true: 0, false: 1}[name == "Hisense 55U8H"]; said != want {
			t.Errorf("%s: the user had to say %d times where a control stops, not %d", name, said, want)
		}
		if v := s.Controls["Red Brightness"]; v != -10 {
			t.Errorf("%s: Red Brightness ended at %v", name, v)
		}
		rs := s.PhaseReadings(ColorPhase("Red"), 1)
		t.Logf("%s: red %.1f -> %.1f, stopped with %q", name, rs[0].Eval.DE, best(rs).Eval.DE, s.Stops["color:Red/1"])
		if best(rs).Eval.DE >= rs[0].Eval.DE-1 {
			t.Errorf("%s: red went from %.1f to %.1f", name, rs[0].Eval.DE, best(rs).Eval.DE)
		}
	}
}

func TestStopsAt(t *testing.T) {
	s := session.New(session.Setup{TV: "Some TV", Format: patterns.HDR10, Color: true}, t.TempDir())
	s.Phase = ColorPhase("Red")
	p, _ := s.ColorPatch("White")
	s.AddReading(session.Reading{Phase: ColorPhase("White"), Cycle: 1, Level: p.Level, Color: p.Color, XYZ: p.Rel.Scale(92)})
	p, _ = s.ColorPatch("Red")
	s.AddReading(session.Reading{Phase: s.Phase, Cycle: 1, Level: p.Level, Color: p.Color, XYZ: p.Rel.Scale(140), Eval: Evaluate(s, p, p.Rel.Scale(140))})
	st := Next(s)
	if len(st.Changes) != 1 || st.Changes[0].Control != "Red Brightness" || st.Changes[0].To != -5 {
		t.Fatalf("%+v", st)
	}
	for _, v := range []float64{-5, -9, 1} {
		if err := StopsAt(s, "Red Brightness", v); err == nil {
			t.Errorf("took %v as the end on the way from 0 to -5", v)
		}
	}
	if err := StopsAt(s, "Green Brightness", -2); err == nil {
		t.Error("took the end of a control that wasn't asked for")
	}
	if err := StopsAt(s, "Red Brightness", 0); err != nil || s.ToEnd != nil {
		t.Fatal(s.ToEnd, err)
	}
	if st := Next(s); len(st.Changes) > 0 && st.Changes[0].Control == "Red Brightness" {
		t.Errorf("still asks for %+v", st.Changes[0])
	}
	if got := within(s, "Blue Brightness", -3); got != 0 {
		t.Errorf("Blue Brightness may go to %v", got)
	}
	if got := within(s, "Brightness", -3); got != -3 {
		t.Errorf("the TV's own Brightness is taken for the color tuner's: %v", got)
	}
	// The next session for the TV knows it, and a value past the end wins.
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	ends := session.EndsOf(s.Path()[:strings.LastIndexAny(s.Path(), `/\`)], session.Setup{TV: "some tv "})
	if l := ends["Color Brightness"]; l.Down == nil || *l.Down != 0 || l.Up != nil {
		t.Fatalf("the next session knows %+v", ends)
	}
	if _, err := s.AddAdjustment("Green Brightness", -2, false); err != nil {
		t.Fatal(err)
	}
	if got := within(s, "Red Brightness", -3); got != -3 {
		t.Errorf("went past the end, and the app still stops at %v", got)
	}
}

// Several changes before one reading can't be told apart, so the app says so.
func TestSeveralColorChanges(t *testing.T) {
	s := session.New(session.Setup{TV: "Hisense 55U8H", Format: patterns.HDR10, Color: true}, "")
	s.Phase = ColorPhase("Red")
	read := func(y, cx, cy float64) {
		p, _ := s.ColorPatch("Red")
		c := colorsci.XYZ{X: y * cx / cy, Y: y, Z: y * (1 - cx - cy) / cy}
		s.AddReading(session.Reading{Phase: s.Phase, Cycle: 1, Level: p.Level, Color: p.Color, XYZ: c, Eval: Evaluate(s, p, c)})
	}
	w, _ := s.ColorPatch("White")
	s.AddReading(session.Reading{Phase: ColorPhase("White"), Cycle: 1, Level: w.Level, Color: w.Color, XYZ: colorsci.D65(83.98)})
	// The first real red: three settings at once, and Brightness at its end.
	read(23.577, 0.6674, 0.3172)
	for c, v := range map[string]float64{"Red Hue": 6, "Red Saturation": 1, "Red Brightness": -10} {
		if _, err := s.AddAdjustment(c, v, false); err != nil {
			t.Fatal(err)
		}
	}
	read(25.221, 0.6374, 0.3434)
	st := Next(s)
	t.Logf("%s %+v", st.Message, st.Changes)
	if st.Kind == "adjust" && st.Phase == ColorPhase("Red") && (st.Changes[0].To < -10 || !strings.Contains(st.Message, "Several settings changed")) {
		t.Errorf("%s %+v", st.Message, st.Changes)
	}
}

// Saying where a control stops changes nothing. The app then asks to set it to
// that, and reads only once the user has.
func TestSetToEnd(t *testing.T) {
	tv := func() *session.Session {
		s := session.New(session.Setup{TV: "Some TV", Format: patterns.HDR10, Color: true}, "")
		for _, c := range []string{"White", "Red"} {
			s.Phase = ColorPhase(c)
			p, _ := s.ColorPatch(c)
			x := p.Rel.Scale(map[string]float64{"White": 92, "Red": 140}[c])
			s.AddReading(session.Reading{Phase: s.Phase, Cycle: 1, Level: p.Level, Color: p.Color, XYZ: x, Eval: Evaluate(s, p, x)})
		}
		if err := StopsAt(s, "Red Brightness", -3); err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := tv()
	st := Next(s)
	if len(s.Adjustments) != 0 || s.Controls["Red Brightness"] != 0 {
		t.Fatalf("a change was logged: %+v", s.Adjustments)
	}
	if st.Kind != "adjust" || !st.AtEnd || len(st.Changes) != 1 || st.Changes[0].To != -3 || st.Suggestion == nil || st.Patch.Color != "Red" {
		t.Fatalf("%+v", st)
	}
	if err := StopsAt(s, "Red Brightness", -1); err == nil {
		t.Error("took another end while setting this one")
	}
	if _, err := s.AddAdjustment("Red Brightness", -3, true); err != nil {
		t.Fatal(err)
	}
	if st := Next(s); st.Kind != "read" || st.AtEnd {
		t.Errorf("after setting it: %+v", st)
	}
	// Leaving red as it is ends it too.
	s = tv()
	if err := Skip(s, s.Phase, false); err != nil {
		t.Fatal(err)
	}
	if st := Next(s); st.AtEnd || s.ToEnd != nil || st.Phase != ColorPhase("Green") {
		t.Errorf("after skipping: %+v", st)
	}
}
