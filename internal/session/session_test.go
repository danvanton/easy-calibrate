package session

import (
	"os"
	"testing"
	"time"
)

func TestNewSessionsDontOverwrite(t *testing.T) {
	dir := t.TempDir()
	a := New(Setup{}, dir)
	if err := a.Save(); err != nil {
		t.Fatal(err)
	}
	b := New(Setup{}, dir)
	if err := b.Save(); err != nil {
		t.Fatal(err)
	}
	if a.Path() == b.Path() {
		t.Fatalf("both sessions saved to %s", a.Path())
	}
	now := time.Now()
	for _, x := range []*Session{a, b} { // a tie in file times, as on Windows
		if err := os.Chtimes(x.Path(), now, now); err != nil {
			t.Fatal(err)
		}
	}
	latest, err := Latest(dir)
	if err != nil || latest == nil || latest.ID != b.ID {
		t.Fatalf("latest = %v, %v; want %s", latest, err, b.ID)
	}
}

func TestCloneIsDeep(t *testing.T) {
	s := New(Setup{}, t.TempDir())
	c, err := s.Clone()
	if err != nil {
		t.Fatal(err)
	}
	c.Stops["gain/1"] = "pass"
	c.Controls["Red Gain"] = 5
	if len(s.Stops) != 0 || s.Controls["Red Gain"] != 0 {
		t.Fatal("changing the clone changed the session")
	}
	if c.Path() != "" {
		t.Fatal("clone must not be saveable")
	}
}
