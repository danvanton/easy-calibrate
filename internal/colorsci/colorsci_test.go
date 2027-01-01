package colorsci

import (
	"math"
	"testing"
)

// Reference pairs from Sharma, Wu and Dalal, "The CIEDE2000 color-difference
// formula: implementation notes, supplementary test data".
func TestDeltaE2000Sharma(t *testing.T) {
	cases := []struct {
		a, b Lab
		want float64
	}{
		{Lab{50, 2.6772, -79.7751}, Lab{50, 0, -82.7485}, 2.0425},
		{Lab{50, 3.1571, -77.2803}, Lab{50, 0, -82.7485}, 2.8615},
		{Lab{50, 2.8361, -74.0200}, Lab{50, 0, -82.7485}, 3.4412},
		{Lab{50, -1.3802, -84.2814}, Lab{50, 0, -82.7485}, 1.0000},
		{Lab{50, 0, 0}, Lab{50, -1, 2}, 2.3669},
		{Lab{50, 2.49, -0.001}, Lab{50, -2.49, 0.0009}, 7.1792},
		{Lab{50, 2.5, 0}, Lab{73, 25, -18}, 27.1492},
		{Lab{50, 2.5, 0}, Lab{61, -5, 29}, 22.8977},
		{Lab{60.2574, -34.0099, 36.2677}, Lab{60.4626, -34.1751, 39.4387}, 1.2644},
		{Lab{22.7233, 20.0904, -46.6940}, Lab{23.0331, 14.9730, -42.5619}, 2.0373},
		{Lab{90.8027, -2.0831, 1.4410}, Lab{91.1528, -1.6435, 0.0447}, 1.4441},
		{Lab{2.0776, 0.0795, -1.1350}, Lab{0.9033, -0.0636, -0.5514}, 0.9082},
	}
	for i, c := range cases {
		got := DeltaE2000(c.a, c.b)
		if math.Abs(got-c.want) > 1e-4 {
			t.Errorf("pair %d: got %.4f want %.4f", i+1, got, c.want)
		}
		if back := DeltaE2000(c.b, c.a); math.Abs(back-got) > 1e-9 {
			t.Errorf("pair %d not symmetric: %.6f vs %.6f", i+1, got, back)
		}
	}
}

func TestPQ(t *testing.T) {
	if got := PQToNits(1); math.Abs(got-10000) > 1e-6 {
		t.Fatalf("PQ(1) = %v", got)
	}
	// 100 nits is close to PQ code 0.5081.
	if got := NitsToPQ(100); math.Abs(got-0.5081) > 1e-3 {
		t.Fatalf("PQ^-1(100) = %v", got)
	}
	for _, n := range []float64{0.01, 1, 48, 203, 1000, 4000} {
		if back := PQToNits(NitsToPQ(n)); math.Abs(back-n)/n > 1e-9 {
			t.Errorf("round trip %v -> %v", n, back)
		}
	}
}

func TestD65IsNeutral(t *testing.T) {
	for _, g := range []Gamut{Rec709, Rec2020} {
		b := RGBBalance(D65(42), g)
		if math.Abs(b.R-100) > 0.01 || math.Abs(b.G-100) > 0.01 || math.Abs(b.B-100) > 0.01 {
			t.Errorf("gamut %d: D65 balance %+v", g, b)
		}
	}
	if de := GrayDeltaE2000(D65(120)); de > 1e-9 {
		t.Errorf("D65 dE = %v", de)
	}
	if cct := CCT(D65(1)); math.Abs(cct-6504) > 5 {
		t.Errorf("D65 CCT = %v", cct)
	}
}

func TestBlueGrayIsBlue(t *testing.T) {
	// A gray with too much blue: slightly lower x and y than D65.
	c := FromxyY(0.305, 0.320, 100)
	b := RGBBalance(c, Rec709)
	if b.B <= 100 || b.R >= 100 {
		t.Fatalf("expected blue high, red low: %+v", b)
	}
	if CCT(c) <= 6504 {
		t.Fatalf("expected CCT above D65, got %v", CCT(c))
	}
	if de := GrayDeltaE2000(c); de < 1 {
		t.Fatalf("expected visible error, got %v", de)
	}
}

func TestBT1886Endpoints(t *testing.T) {
	if got := BT1886(1, 100, 0.05); math.Abs(got-100) > 1e-9 {
		t.Fatalf("white %v", got)
	}
	if got := BT1886(0, 100, 0.05); math.Abs(got-0.05) > 1e-9 {
		t.Fatalf("black %v", got)
	}
}

func TestGrayDeltaE2000RefScalesDarkGrays(t *testing.T) {
	tint := func(Y float64) XYZ { x, y := 0.3127+0.004, 0.3290; return FromxyY(x, y, Y) }
	bright := GrayDeltaE2000Ref(tint(100), 100)
	dark := GrayDeltaE2000Ref(tint(5), 100)
	if !(dark < bright) {
		t.Fatalf("dark %.2f should score lower than bright %.2f against the same white", dark, bright)
	}
	if got, want := GrayDeltaE2000Ref(tint(5), 0), GrayDeltaE2000(tint(5)); got != want {
		t.Fatalf("no white should fall back to own luminance: %v vs %v", got, want)
	}
}

// White can read darker than black when the meter is off the screen.
func TestBT1886Backwards(t *testing.T) {
	for _, white := range []float64{0, 0.01, 0.02} {
		if y := BT1886(0.5, white, 0.02); y != white {
			t.Errorf("white %v: %v", white, y)
		}
	}
}
