package guide

import (
	"testing"

	"github.com/danvanton/easy-calibrate/internal/meter"
	"github.com/danvanton/easy-calibrate/internal/patterns"
	"github.com/danvanton/easy-calibrate/internal/session"
)

// ReadsNext has to agree with what the next step turns out to be.
func TestReadsNext(t *testing.T) {
	for _, monitor := range []bool{false, true} {
		yes := 0
		for i, steps := 0, sessionSteps(t, monitor); i < len(steps)-1; i++ {
			st, next := steps[i], steps[i+1]
			if st.Kind != "adjust" {
				if st.ReadsNext {
					t.Errorf("%s %s reads next", st.Phase, st.Kind)
				}
				continue
			}
			same := next.Kind == "read" && next.Patch.File == st.Patch.File
			if want := same && !monitor; st.ReadsNext != want {
				t.Errorf("%s: %v, and then comes %s %s", st.Phase, st.ReadsNext, next.Phase, next.Kind)
			}
			if st.ReadsNext {
				yes++
			}
		}
		if (yes == 0) != monitor {
			t.Errorf("monitor %v: %d read next", monitor, yes)
		}
	}
}

func sessionSteps(t *testing.T, monitor bool) (steps []Step) {
	t.Helper()
	tv := meter.NewSimTV(false)
	s := session.New(session.Setup{Format: patterns.SDR, Color: true, Monitor: monitor, Level: session.Thorough, Controls: map[string]float64{}}, "")
	for i := 0; i < 400; i++ {
		st := Next(s)
		st.ReadsNext = ReadsNext(s, st)
		steps = append(steps, st)
		var err error
		switch st.Kind {
		case "done":
			return steps
		case "choose":
			if st.Phase == PhaseTouchAsk {
				err = ChooseTouchUp(s, true)
			} else {
				err = ChooseFine(s, 0)
			}
		case "enter":
			for _, c := range st.Controls {
				if err = s.Correct(c, 50); err != nil {
					break
				}
			}
		case "read":
			tv.ShowColor(st.Patch.Signal, st.Patch.Color, st.Patch.Rel)
			x := tv.XYZ()
			s.AddReading(session.Reading{Phase: st.Phase, Cycle: st.Cycle, Level: st.Patch.Level, Color: st.Patch.Color, XYZ: x, Eval: Evaluate(s, *st.Patch, x)})
		case "adjust":
			apply(t, s, tv, st)
		default:
			err = Skip(s, st.Phase, true)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	t.Fatal("didn't finish")
	return nil
}
