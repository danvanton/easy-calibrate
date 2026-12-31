package session

import "testing"

func TestCorrectReachesUndoAndEnd(t *testing.T) {
	s := New(Setup{}, "")
	s.Phase = "gain"
	s.AddReading(Reading{Level: 80})
	if _, err := s.AddAdjustment("Red Gain", 5, true); err != nil {
		t.Fatal(err)
	}
	s.AddReading(Reading{Level: 80})
	up := 5.0
	s.Learned = map[int]bool{1: true}
	s.Sensitivity["Red Gain"] = 9
	s.Limits = map[string]Limit{"Red Gain": {Up: &up}}
	last := s.AddReading(Reading{Level: 80})
	s.Finish()

	if err := s.Correct("red gain", 2); err != nil {
		t.Fatal(err)
	}
	if s.Controls["Red Gain"] != 2 || len(s.Controls) != 6 {
		t.Errorf("controls: %v", s.Controls)
	}
	if s.End.Controls["Red Gain"] != 2 {
		t.Errorf("the finished settings kept the wrong value: %v", s.End.Controls)
	}
	u, _ := s.UndoPointOf(last.ID)
	if err := s.Discard(last.ID, u); err != nil {
		t.Fatal(err)
	}
	if len(s.Sensitivity) != 0 || len(s.Limits) != 0 {
		t.Errorf("a redo brought back what the wrong number taught: %v %v", s.Sensitivity, s.Limits)
	}
}
