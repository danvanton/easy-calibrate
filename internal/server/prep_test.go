package server

import (
	"math"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

// prepRun answers the guided setup through the API until it is over, and
// returns the screens it went through. pick overrides the usual answer.
func prepRun(t *testing.T, cfg Config, setup map[string]any, pick func(st stateResp) map[string]any) (stateResp, []string) {
	t.Helper()
	h := New(cfg, fstest.MapFS{}).Handler()
	setup["guided"], setup["tv"] = true, "Hisense 55U8H"
	if w := post(t, h, "/api/session", map[string]any{"setup": setup, "meter": map[string]any{"kind": "sim"}}); w.Code != 200 {
		t.Fatalf("new session: %d %s", w.Code, w.Body)
	}
	var seen []string
	usual := map[string]string{"prep:mode": "FILMMAKER MODE", "prep:sensor": "Off", "prep:energy": "Off", "prep:dimming": "High",
		"prep:presetname": "Standard", "prep:backlight": "60", "prep:gammaname": "BT.1886", "prep:curve": "ST.2084"}
	for i := 0; i < 80; i++ {
		// The app is closed and opened again between all steps.
		h = New(cfg, fstest.MapFS{}).Handler()
		st := state(t, h)
		if st.Step.Prep == nil {
			return st, seen
		}
		seen = append(seen, st.Step.Phase+"|"+st.Step.Title)
		if st.Step.Kind == "read" {
			if w := post(t, h, "/api/read", nil); w.Code != 200 {
				t.Fatalf("read: %d %s", w.Code, w.Body)
			}
			continue
		}
		body := map[string]any{"action": "", "value": usual[st.Step.Phase], "values": map[string]float64{}}
		for _, a := range st.Step.Prep.Actions {
			if a.Primary {
				body["action"] = a.ID
			}
		}
		for j, n := range st.Step.Prep.Numbers {
			body["values"].(map[string]float64)[n] = float64(j)
		}
		if pick != nil {
			for k, v := range pick(st) {
				body[k] = v
			}
		}
		body["phase"] = st.Step.Phase
		if w := post(t, h, "/api/prep", body); w.Code != 200 {
			t.Fatalf("%s %v: %d %s", st.Step.Phase, body, w.Code, w.Body)
		}
	}
	t.Fatalf("the guided setup did not finish: %v", seen)
	return stateResp{}, nil
}

// tryNext tries the demo TV's other choices in turn.
func tryNext(names ...string) func(stateResp) map[string]any {
	return func(st stateResp) map[string]any {
		for _, a := range st.Step.Prep.Actions {
			if a.Primary && a.ID == "try" {
				n := names[0]
				names = names[1:]
				return map[string]any{"value": n}
			}
		}
		return nil
	}
}

func count(seen []string, phase string) (n int) {
	for _, s := range seen {
		if strings.HasPrefix(s, phase+"|") {
			n++
		}
	}
	return n
}

func TestPrepSDR(t *testing.T) {
	cfg := Config{SessionDir: t.TempDir(), SimDelay: time.Nanosecond}
	st, seen := prepRun(t, cfg, map[string]any{"format": "sdr", "beforeSweep": true, "brightness": true}, tryNext("Warm1", "Warm2"))
	s := st.Session
	if s.Phase != "before" {
		t.Fatalf("phase %s", s.Phase)
	}
	// Warm1 is the closest of the demo TV's presets, and it was put back if
	// Warm2 was tried after it. Its BT.1886 is gamma 2.2, and that was kept.
	if s.Setup.Preset != "Warm1" || s.Setup.SDRGamma != "2.2" || s.Choice("Gamma") != "BT.1886" || s.Choice("Backlight") != "60" {
		t.Errorf("preset %q target %q settings %v\n%s", s.Setup.Preset, s.Setup.SDRGamma, s.Setup.Settings, strings.Join(seen, "\n"))
	}
	if s.Start.Preset != "Warm1" || s.Controls["Contrast"] != 1 || s.Controls["Blue Offset"] != 5 {
		t.Errorf("start %+v controls %v", s.Start, s.Controls)
	}
	if count(seen, "prep:gamma") != 0 || count(seen, "prep:check") != 1 {
		t.Errorf("screens: %s", strings.Join(seen, "\n"))
	}
	// The calibration doesn't ask about Gamma again.
	h := New(cfg, fstest.MapFS{}).Handler()
	for i := 0; i < 40; i++ {
		st = state(t, h)
		if st.Step.Phase == "gamma" {
			t.Fatalf("asked for Gamma again: %s", st.Step.Title)
		}
		if st.Step.Phase == "brightness" || st.Step.Kind != "read" {
			break
		}
		post(t, h, "/api/read", nil)
	}
	if _, ok := st.StopText["gamma/1"]; !ok {
		t.Errorf("stops %v, step %+v", st.StopText, st.Step)
	}
}

// Another target than the TV's own look means trying its Gamma choices.
func TestPrepGammaTarget(t *testing.T) {
	try := tryNext("Warm1", "1.8", "2.4")
	st, seen := prepRun(t, Config{SessionDir: t.TempDir(), SimDelay: time.Nanosecond}, map[string]any{"format": "sdr"}, func(st stateResp) map[string]any {
		switch st.Step.Phase {
		case "prep:gammaname":
			return map[string]any{"value": "2.0"}
		case "prep:look":
			return map[string]any{"action": "bt1886"}
		}
		return try(st)
	})
	if s := st.Session; s.Choice("Gamma") != "2.4" || s.Setup.SDRGamma != "bt1886" || s.Phase != "white" {
		t.Errorf("gamma %q target %q phase %s\n%s", s.Choice("Gamma"), s.Setup.SDRGamma, s.Phase, strings.Join(seen, "\n"))
	}
}

func TestPrepHDR(t *testing.T) {
	st, seen := prepRun(t, Config{SessionDir: t.TempDir(), SimDelay: time.Nanosecond}, map[string]any{"format": "hdr10"}, tryNext("Warm1", "Warm2"))
	s := st.Session
	if s.Setup.Preset != "Warm1" || s.Choice("Gamma") != "ST.2084" || count(seen, "prep:look")+count(seen, "prep:gammaname") != 0 {
		t.Errorf("preset %q settings %v\n%s", s.Setup.Preset, s.Setup.Settings, strings.Join(seen, "\n"))
	}
	for _, r := range s.Readings {
		if r.Phase == "prep:preset" && r.Level == 100 {
			t.Error("Color Temperature was compared at the TV's peak")
		}
	}
}

// A mode that changed with the file makes everything before it void.
func TestPrepModeChanged(t *testing.T) {
	changed := false
	st, seen := prepRun(t, Config{SessionDir: t.TempDir(), SimDelay: time.Nanosecond}, map[string]any{"format": "sdr"}, func(st stateResp) map[string]any {
		if st.Step.Phase == "prep:check" && !changed {
			changed = true
			return map[string]any{"action": "changed"}
		}
		return tryNext("Warm1")(st)
	})
	if count(seen, "prep:mode") != 2 || count(seen, "prep:check") != 2 || st.Session.PrepFrom == 0 {
		t.Errorf("screens: %s", strings.Join(seen, "\n"))
	}
	whites := 0
	for _, r := range st.Session.Readings {
		if r.Phase == "prep:backlight" {
			whites++
		}
	}
	if whites != 2 {
		t.Errorf("white was read %d times, want 2", whites)
	}
}

// Back goes to the screen before, and leaving starts the calibration.
func TestPrepBackAndLeave(t *testing.T) {
	back := 0
	st, seen := prepRun(t, Config{SessionDir: t.TempDir(), SimDelay: time.Nanosecond}, map[string]any{"format": "sdr"}, func(st stateResp) map[string]any {
		if st.Step.Phase == "prep:dimming" {
			if back++; back == 1 {
				return map[string]any{"action": "back"}
			}
			return map[string]any{"action": "leave"}
		}
		return nil
	})
	if count(seen, "prep:energy") != 2 || st.Session.Phase != "white" || st.Session.Start.Settings["Light sensor"] != "Off" {
		t.Errorf("phase %s\n%s", st.Session.Phase, strings.Join(seen, "\n"))
	}
}

// The first SDR run on a real U8H: 375 nits, and a BT1886 that measured 86 nits at
// 50 %. Both were how the viewer liked it, so neither may be argued with.
func TestPrepKeepsTheLook(t *testing.T) {
	dir := t.TempDir()
	srv := New(Config{SessionDir: dir, SimDelay: time.Nanosecond}, fstest.MapFS{})
	h := srv.Handler()
	post(t, h, "/api/session", map[string]any{"setup": map[string]any{"format": "sdr", "guided": true, "preset": "Warm1", "pictureMode": "X",
		"settings": map[string]string{"Gamma / ST.2084": "BT1886", "Light sensor": "Off", "Energy saving": "Off", "Local dimming": "High"}},
		"meter": map[string]any{"kind": "sim"}})
	srv.simTV.Peak, srv.simTV.Black, srv.simTV.BrightOK = 375, 0, srv.simTV.Bright
	srv.simTV.Gammas = map[string]float64{"BT1886": math.Log(86.0/375) / math.Log(0.5)}
	srv.simTV.GainErr, srv.simTV.OffsetErr, srv.simTV.Presets = [3]float64{}, [3]float64{}, nil
	for i := 0; i < 40; i++ {
		srv.mu.Lock()
		if srv.simTV != nil {
			srv.simTV.Presets = nil
		}
		srv.mu.Unlock()
		st := state(t, h)
		if st.Step.Phase == "prep:look" && st.Step.Kind == "prep" {
			if !strings.Contains(st.Step.Message, "The TV calls this BT1886") || st.Step.Prep.Actions[0].Hint != "Target: gamma 2.2, the nearest standard." {
				t.Errorf("%s %+v", st.Step.Message, st.Step.Prep.Actions)
			}
			if st.Session.Setup.Settings["Gamma / ST.2084"] != "BT1886" {
				t.Errorf("settings %v", st.Session.Setup.Settings)
			}
			return
		}
		if st.Step.Kind == "read" {
			post(t, h, "/api/read", nil)
			continue
		}
		if w := post(t, h, "/api/prep", map[string]any{"phase": st.Step.Phase, "action": st.Step.Prep.Actions[0].ID, "value": st.Step.Prep.Value}); w.Code != 200 {
			t.Fatalf("%s: %s", st.Step.Phase, w.Body)
		}
	}
	t.Fatal("no look screen")
}

// Reading white again isn't a mode change, so going back to the first screen
// mustn't say so.
func TestPrepAgainIsNotAModeChange(t *testing.T) {
	again := false
	prepRun(t, Config{SessionDir: t.TempDir(), SimDelay: time.Nanosecond}, map[string]any{"format": "sdr"}, func(st stateResp) map[string]any {
		switch {
		case st.Step.Phase == "prep:backlight" && !again:
			again = true
			return map[string]any{"action": "again"}
		case st.Step.Phase == "prep:mode" && again:
			if strings.Contains(st.Step.Title, "again") {
				t.Errorf("title %q after only reading white again", st.Step.Title)
			}
			return map[string]any{"action": "leave"}
		case again:
			return map[string]any{"action": "back"}
		}
		return nil
	})
}

// "It's off" has to record that, whatever a saved profile said before.
func TestPrepItsOff(t *testing.T) {
	for _, was := range []string{"", "On"} {
		h := New(Config{SessionDir: t.TempDir(), SimDelay: time.Nanosecond}, fstest.MapFS{}).Handler()
		post(t, h, "/api/session", map[string]any{"setup": map[string]any{"guided": true, "pictureMode": "X", "settings": map[string]string{"Light sensor": was}}, "meter": map[string]any{"kind": "sim"}})
		for i := 0; i < 2; i++ {
			st := state(t, h)
			if w := post(t, h, "/api/prep", map[string]any{"phase": st.Step.Phase, "action": "next", "value": st.Step.Prep.Value}); w.Code != 200 {
				t.Errorf("was %q: %s", was, w.Body)
			}
		}
		if got := state(t, h).Session.Setup.Settings["Light sensor"]; got != "Off" {
			t.Errorf("was %q, recorded %q", was, got)
		}
	}
}
