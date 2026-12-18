package meter

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// fakeSpotread mimics spotread's prompts closely enough to exercise the
// driver: a prompt without a trailing newline, one key per reading, q to quit.
const fakeSpotread = `#!/bin/sh
echo "Measure spot values, Version 3.1.0 (fake)"
for a in "$@"; do
  if [ "$a" = "-O" ]; then
    echo " Result is XYZ: 95.047000 100.000000 108.883000, Yxy: 100.000000 0.312700 0.329000"
    exit 0
  fi
done
n=0
while true; do
  printf "\nPlace instrument on spot to be measured,\nand hit [A-Z] to read white and setup FWA compensation (keyed to letter)\n[a-z] to read and make FWA compensated reading from keyed reference\n'r' to set reference, 's' to save spectrum,\n'h' to toggle high res., 'k' to do a calibration\nHit ESC or Q to exit, any other key to take a reading: "
  c=$(dd bs=1 count=1 2>/dev/null)
  case "$c" in
    q|Q|"") echo; exit 0;;
  esac
  n=$((n+1))
  if [ "$n" = "3" ]; then
    echo
    echo "Spot read failed due to the instrument being unable to read"
    printf "Hit Esc or Q to give up, any other key to retry:"
    continue
  fi
  echo
  echo " Result is XYZ: $((n*10)).000000 $((n*10+1)).500000 12.000000, Yxy: 1 0.3 0.3"
  echo
done
`

func writeFake(t *testing.T) string {
	if runtime.GOOS == "windows" {
		t.Skip("fake spotread is a shell script")
	}
	p := filepath.Join(t.TempDir(), "spotread")
	if err := os.WriteFile(p, []byte(fakeSpotread), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestSpotreadSession(t *testing.T) {
	sr, err := NewSpotread(SpotreadConfig{Path: writeFake(t), Mode: Session, Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer sr.Close()
	ctx := context.Background()
	for i, wantY := range []float64{11.5, 21.5} {
		r, err := sr.Read(ctx)
		if err != nil {
			t.Fatalf("read %d: %v", i, err)
		}
		if math.Abs(r.XYZ.Y-wantY) > 1e-9 {
			t.Fatalf("read %d: Y=%v want %v (raw %q)", i, r.XYZ.Y, wantY, r.Raw)
		}
	}
	// Third reading fails in the fake; the driver must report it and recover.
	if _, err := sr.Read(ctx); err == nil {
		t.Fatal("expected a failed reading")
	}
	r, err := sr.Read(ctx)
	if err != nil {
		t.Fatalf("after restart: %v", err)
	}
	if r.XYZ.Y != 11.5 {
		t.Fatalf("after restart Y=%v", r.XYZ.Y)
	}
}

func TestSpotreadOneShot(t *testing.T) {
	sr, err := NewSpotread(SpotreadConfig{Path: writeFake(t), Mode: OneShot, Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	r, err := sr.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if r.XYZ.Y != 100 || r.XYZ.X != 95.047 {
		t.Fatalf("got %+v", r.XYZ)
	}
}

func TestParseResult(t *testing.T) {
	out := "junk\n Result is XYZ: 1.5 2.25 3.0, Yxy: 2.25 0.22 0.33\nmore\n Result is XYZ: 4.000000 5.000000 6.000000, D50 Lab: 1 2 3\n"
	r, err := ParseResult(out)
	if err != nil {
		t.Fatal(err)
	}
	if r.XYZ.Y != 5 || r.Raw != "Result is XYZ: 4.000000 5.000000 6.000000, D50 Lab: 1 2 3" {
		t.Fatalf("got %+v", r)
	}
}

func TestSimRespondsToAdjustments(t *testing.T) {
	tv := NewSimTV(false)
	tv.Noise = 0
	tv.Show(0.8)
	before := tv.XYZ()
	tv.Adjust("Blue Gain", -5)
	after := tv.XYZ()
	if after.Z >= before.Z {
		t.Fatalf("lowering blue gain should lower Z: %v -> %v", before.Z, after.Z)
	}
}
