package guide

import (
	"math"
	"strings"
	"testing"

	"github.com/danvanton/easy-calibrate/internal/colorsci"
	"github.com/danvanton/easy-calibrate/internal/meter"
	"github.com/danvanton/easy-calibrate/internal/patterns"
	"github.com/danvanton/easy-calibrate/internal/session"
)

// likeU8H is a TV that behaves like the first real one did: red tops out near
// the peak, the dark grays are lifted, offsets are strong and reach into the
// bright grays, the menus don't start at 0, and the meter misses blue in the
// dark. The numbers are from that session.
func likeU8H() *meter.SimTV {
	tv := meter.NewSimTV(true)
	tv.Peak = 1100
	tv.GainErr = [3]float64{-4, 4, 9}
	tv.OffsetErr = [3]float64{-5, 3, 90}
	tv.GainStep, tv.OffsetStep = 0.45, 4
	tv.OffsetLift = 0.03
	tv.Ceil = [3]float64{1010, 0, 0}
	tv.BlindBlue = 0.4
	return tv
}

func TestLikeU8H(t *testing.T) {
	for _, level := range []session.Level{session.Quick, session.Thorough} {
		tv := likeU8H()
		s := session.New(session.Setup{Format: patterns.HDR10, BeforeSweep: true, Brightness: true, Level: level}, "")
		steps := walkOn(t, s, tv, 0)
		for _, a := range s.Adjustments {
			t.Logf("%s/%d %s %v -> %v", a.Phase, a.Cycle, a.Control, a.Before, a.After)
			if isWhiteBalance(a.Phase) && math.Abs(a.After-a.Before) > 20 {
				t.Errorf("a change of %v clicks", a.After-a.Before)
			}
		}
		t.Log(s.Stops, s.GainLevel)
		if s.GainLevel != 70 {
			t.Errorf("Gain patch %v, want 70: 80 asks for more than the TV has", s.GainLevel)
		}
		if v := s.Controls[session.Brightness]; v != 47 {
			t.Errorf("Brightness %v, want 47", v)
		}
		for _, l := range []float64{20, 40, 60, 70} {
			if de := finalDE(s, l); de >= 3 {
				t.Errorf("%s: %v%% gray ended at %.1f", level, l, de)
			}
		}
		if n := len(s.Adjustments); n > 20 {
			t.Errorf("%s: %d changes", level, n)
		}
		if steps[0].Patch.Level != 100 {
			t.Error("white wasn't read first")
		}
		// The score shown live is the score in the report.
		for _, r := range s.Readings {
			if r.Phase == PhaseBefore && r.Level == 10 && r.Eval.DE > 5 {
				t.Errorf("10%% scored %.1f live", r.Eval.DE)
			}
		}
	}
}

// A control that has run out isn't asked for again: it goes back, and the
// other colors come down instead.
func TestNoResponse(t *testing.T) {
	tv := meter.NewSimTV(true)
	tv.GainErr = [3]float64{0, 0, 0}
	tv.Ceil = [3]float64{570, 0, 0} // 70 % gray is 623 nits
	s := session.New(session.Setup{Format: patterns.HDR10}, "")
	s.Setup.PassDE = 2
	steps := walkOn(t, s, tv, 0)
	raised, back, told := 0, false, false
	for _, a := range s.Adjustments {
		t.Logf("%s/%d %s %v -> %v", a.Phase, a.Cycle, a.Control, a.Before, a.After)
		if a.Control == "Red Gain" && a.After > a.Before {
			raised++
		}
		back = back || (a.Control == "Red Gain" && a.After == 0)
	}
	for _, st := range steps {
		for _, c := range st.Changes {
			told = told || strings.Contains(c.Why, "nothing more to give")
		}
	}
	if raised != 1 || !back || !told {
		t.Errorf("raised Red Gain %d times, put back %v, explained %v", raised, back, told)
	}
	if s.Controls["Green Gain"] >= 0 || s.Controls["Blue Gain"] >= 0 {
		t.Errorf("controls %v, want green and blue lowered", s.Controls)
	}
	if de := finalDE(s, 70); de >= 2 {
		t.Errorf("70%% gray ended at %.1f", de)
	}
}

func gainSession() *session.Session {
	s := session.New(session.Setup{Format: patterns.SDR}, "")
	s.Phase = PhaseGain
	return s
}

func readBalance(s *session.Session, r, g, b float64) {
	c := colorsci.RGBToXYZ([3]float64{r / 2, g / 2, b / 2}, colorsci.Rec709)
	s.AddReading(session.Reading{Level: 80, XYZ: c, Eval: Evaluate(s, s.Patch(80), c)})
}

// From the real session: Red Gain 0 to 10 did nothing, yet going back to 0
// lost 3 %. So the end of its range is 10, not 0.
func TestLimitMovesWhenComingBackHasAnEffect(t *testing.T) {
	s := gainSession()
	readBalance(s, 94, 102, 108)
	s.AddAdjustment("Red Gain", 10, true)
	readBalance(s, 94, 102, 108)
	learn(s, PhaseGain, 1)
	if l := s.Limits["Red Gain"]; l.Up == nil || *l.Up != 0 {
		t.Fatalf("limit %+v, want 0", l)
	}
	if back := pastLimits(s, phaseControls(s, PhaseGain)); len(back) != 1 || back[0].To != 0 {
		t.Fatalf("put back %+v", back)
	}
	s.AddAdjustment("Red Gain", 0, true)
	readBalance(s, 90, 102, 108)
	learn(s, PhaseGain, 1)
	if l := s.Limits["Red Gain"]; l.Up == nil || *l.Up != 10 {
		t.Fatalf("limit %+v, want 10", l)
	}
}

// Dimming as the TV warms up isn't an effect of a control.
func TestLearnIgnoresDrift(t *testing.T) {
	s := gainSession()
	readBalance(s, 100, 100, 110)
	s.AddAdjustment("Blue Gain", -5, true)
	readBalance(s, 97, 97, 106.7*0.95)
	learn(s, PhaseGain, 1)
	if v := s.Sensitivity["Blue Gain"]; math.Abs(v-1) > 0.02 {
		t.Fatalf("learned %v, want 1", v)
	}
}

func TestFirstChangeIsSmall(t *testing.T) {
	s := gainSession()
	s.Phase = PhaseOffset
	e := session.Eval{Y: 50, Balance: colorsciBalance(97, 95, 146)}
	if sg, _ := suggest(s, phaseControls(s, PhaseOffset), e); sg.Control != "Blue Offset" || sg.Delta != -5 {
		t.Fatalf("first change %+v, want Blue Offset -5", sg)
	}
	s.Sensitivity["Blue Offset"] = 4
	if sg, _ := suggest(s, phaseControls(s, PhaseOffset), e); sg.Delta > -6 || sg.Delta < -11 {
		t.Fatalf("once known: %+v", sg)
	}
}

// Fixing a recorded value isn't a change: nothing is learned from it, and the
// entry that was wrong is what gets fixed.
func TestCorrect(t *testing.T) {
	s := gainSession()
	readBalance(s, 100, 100, 110)
	s.AddAdjustment("Blue Gain", -14, true)
	if err := s.Correct("Blue Gain", -5); err != nil {
		t.Fatal(err)
	}
	if n := len(s.Adjustments); n != 1 || s.Adjustments[0].After != -5 || *s.Adjustments[0].Recorded != -14 {
		t.Fatalf("log %+v", s.Adjustments)
	}
	readBalance(s, 100, 100, 104.5)
	learn(s, PhaseGain, 1)
	if v := s.Sensitivity["Blue Gain"]; math.Abs(v-1) > 0.05 {
		t.Fatalf("learned %v, want 1", v)
	}
	// Already learned from: that lesson was wrong too.
	if err := s.Correct("Blue Gain", -10); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Sensitivity["Blue Gain"]; ok {
		t.Error("kept what it learned from the wrong number")
	}
	// Never changed: the starting value was wrong.
	if err := s.Correct("Red Gain", 3); err != nil {
		t.Fatal(err)
	}
	if s.Start.Controls["Red Gain"] != 3 || len(s.Adjustments) != 1 {
		t.Errorf("start %v", s.Start.Controls)
	}
}

func TestDriftAsksToWait(t *testing.T) {
	s := session.New(session.Setup{Format: patterns.HDR10}, "")
	s.Phase = PhaseNoise
	read := func(y float64) Step {
		st := Next(s)
		readWith(s, st, colorsci.D65(y))
		return Next(s)
	}
	read(1027)
	read(1020)
	if st := read(1014); st.Phase != PhaseNoise || !strings.Contains(st.Message, "warm up") {
		t.Fatalf("while drifting: %+v", st)
	}
	read(1013)
	if st := read(1013.5); st.Phase == PhaseNoise {
		t.Fatalf("once steady: %+v", st)
	}
	if len(s.Notes) != 0 {
		t.Errorf("notes %v", s.Notes)
	}
}

func TestBrightnessAndContrast(t *testing.T) {
	for _, c := range []struct {
		name           string
		format         patterns.Format
		before, enter  bool
		bright, ok     float64
		contrast, want float64
	}{
		{"lifted", patterns.HDR10, true, false, 50, 47, 50, 50},
		{"no before sweep", patterns.HDR10, false, false, 50, 47, 50, 50},
		{"crushed", patterns.HDR10, true, false, 45, 51, 50, 50},
		{"far off", patterns.HDR10, true, false, 60, 47, 50, 50},
		{"values not given", patterns.SDR, true, true, 50, 47, 58, 53},
		{"clipped", patterns.SDR, true, false, 47, 47, 60, 50},
		{"clipped, no before sweep", patterns.SDR, false, false, 47, 47, 60, 50},
		{"SDR", patterns.SDR, true, false, 44, 47, 50, 50},
	} {
		tv := meter.NewSimTV(c.format == patterns.HDR10)
		tv.Bright, tv.BrightOK, tv.Contrast = c.bright, c.ok, c.contrast
		setup := session.Setup{Format: c.format, BeforeSweep: c.before, Brightness: true}
		if !c.enter {
			setup.Controls = map[string]float64{session.Brightness: c.bright, session.Contrast: c.contrast}
		}
		s := session.New(setup, "")
		entered := false
		for _, st := range walkOn(t, s, tv, 0) {
			entered = entered || st.Kind == "enter"
		}
		if tv.Bright != s.Controls[session.Brightness] || tv.Contrast != s.Controls[session.Contrast] && s.Controls[session.Contrast] != 0 {
			t.Fatalf("%s: app and TV disagree", c.name)
		}
		if math.Abs(tv.Bright-c.ok) > 1 || tv.Contrast > c.want+2 || tv.Contrast < c.want-3 {
			t.Errorf("%s: Brightness %v (want %v), Contrast %v (want about %v), stops %v", c.name, tv.Bright, c.ok, tv.Contrast, c.want, s.Stops)
		}
		if entered != c.enter {
			t.Errorf("%s: asked for values: %v", c.name, entered)
		}
		if n := len(s.PhaseAdjustments(PhaseBrightness, 1)); n > 5 {
			t.Errorf("%s: %d Brightness changes", c.name, n)
		}
		if changed := c.bright != tv.Bright || c.contrast != tv.Contrast; changed != (len(s.PhaseReadings(PhasePeak, 1)) > 0) {
			t.Errorf("%s: changed %v, but white read again: %v", c.name, changed, !changed)
		}
	}
}

// Contrast that has no effect on the clipping is put back.
func TestContrastPutBack(t *testing.T) {
	tv := meter.NewSimTV(false)
	tv.Ceil = [3]float64{60, 0, 0} // red runs out whatever Contrast says
	s := session.New(session.Setup{Format: patterns.SDR, BeforeSweep: true, Brightness: true, Controls: map[string]float64{session.Contrast: 50}}, "")
	walkOn(t, s, tv, 0)
	if s.Stops["contrast/1"] != StopReach || s.Controls[session.Contrast] != 50 || tv.Contrast != 50 {
		t.Errorf("stops %v, Contrast %v", s.Stops, s.Controls[session.Contrast])
	}
}

func TestSkipLevels(t *testing.T) {
	s := session.New(session.Setup{Brightness: true}, "")
	s.Phase = PhaseContrast
	if err := Skip(s, PhaseContrast, true); err != nil || s.Phase != PhaseBrightness {
		t.Fatalf("%s %v", s.Phase, err)
	}
	if err := Skip(s, PhaseBrightness, true); err != nil || s.Phase != PhaseNoise {
		t.Fatalf("%s %v", s.Phase, err)
	}
}

// Fine-tuning doesn't chase colors the meter can't see.
func TestFineTuningLikeU8H(t *testing.T) {
	tv := likeU8H()
	s := session.New(session.Setup{Format: patterns.HDR10, Step: 5, BeforeSweep: true, Brightness: true}, "")
	walkOn(t, s, tv, 20)
	t.Log(s.Stops)
	if s.Stops["fine:10/1"] != StopDark || s.Stops["fine:5/1"] != StopDark || len(s.PhaseAdjustments(FinePhase(10), 1)) != 0 {
		t.Errorf("stops %v", s.Stops)
	}
	for _, p := range s.Plan() {
		if p.Level >= 20 && p.Level <= 70 && finalDE(s, p.Level) >= 2 {
			t.Errorf("%s ended at %.1f", p.Name, finalDE(s, p.Level))
		}
		n := 0
		for _, a := range s.PhaseAdjustments(FinePhase(p.Level), 1) {
			if math.Abs(a.After-a.Before) > maxClicks {
				t.Errorf("%+v", a)
			}
			n++
		}
		if n > MaxAdjustments {
			t.Errorf("%s took %d changes", p.Name, n)
		}
	}
}

func TestTintNote(t *testing.T) {
	e := session.Eval{DE: 2.4, Y: 1.32, Balance: colorsciBalance(86, 113, 11)}
	if n := TintNote(e, 3); !strings.Contains(n, "blue is at 11%") {
		t.Errorf("note %q", n)
	}
	e.Balance.B = 98
	if n := TintNote(e, 3); n != "" {
		t.Errorf("note %q", n)
	}
	e.Y = 0.33
	if n := TintNote(e, 3); !strings.Contains(n, "Too dark") {
		t.Errorf("note %q", n)
	}
}
