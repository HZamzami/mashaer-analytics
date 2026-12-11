package geo

import (
	"math"
	"testing"
)

func closed(r [][2]float64) bool { return len(r) >= 4 && r[0] == r[len(r)-1] }

func TestBufferedHullSinglePoint(t *testing.T) {
	r := BufferedHull([]Point{{39.8997, 21.4083}}, DefaultOptions)
	if !closed(r) {
		t.Fatalf("ring not closed: %v", r)
	}
	// A 16-gon of radius 25 m: area ≈ ½·n·r²·sin(2π/n) ≈ 1913 m².
	a := RingAreaM2(r)
	if a < 1800 || a > 2000 {
		t.Errorf("single-point area = %.0f m², want ≈1913", a)
	}
	if a <= 0 {
		t.Error("ring must be counter-clockwise (RFC 7946)")
	}
}

func TestBufferedHullTwoAndCollinear(t *testing.T) {
	two := BufferedHull([]Point{{39.8990, 21.4080}, {39.9000, 21.4080}}, DefaultOptions)
	if !closed(two) || RingAreaM2(two) < 4000 { // ~103 m × 50 m capsule
		t.Errorf("two-point hull too small: %.0f m²", RingAreaM2(two))
	}
	col := BufferedHull([]Point{{39.8990, 21.4080}, {39.8995, 21.4080}, {39.9000, 21.4080}}, DefaultOptions)
	if math.Abs(RingAreaM2(col)-RingAreaM2(two)) > 50 {
		t.Errorf("collinear middle point should not change the hull: %.0f vs %.0f", RingAreaM2(col), RingAreaM2(two))
	}
}

func TestBufferedHullEmpty(t *testing.T) {
	if r := BufferedHull(nil, DefaultOptions); r != nil {
		t.Errorf("empty input should give nil, got %v", r)
	}
}

func TestTrimOutliers(t *testing.T) {
	pts := []Point{{39.8990, 21.4080}, {39.8992, 21.4081}, {39.8991, 21.4079}, {39.8993, 21.4082}, {39.53, 21.25}}
	got := TrimOutliers(pts, 1200)
	if len(got) != 4 {
		t.Fatalf("expected the far point dropped, got %d points", len(got))
	}
	r := BufferedHull(pts, DefaultOptions)
	if a := RingAreaM2(r); a > 20000 {
		t.Errorf("outlier stretched the block: %.0f m²", a)
	}
	// Never empties the set.
	if len(TrimOutliers([]Point{{0, 0}, {1, 1}, {2, 2}}, 1)) == 0 {
		t.Error("TrimOutliers emptied the set")
	}
}

func TestConvexHullSquare(t *testing.T) {
	h := convexHull([]xy{{0, 0}, {1, 0}, {1, 1}, {0, 1}, {0.5, 0.5}})
	if len(h) != 4 {
		t.Errorf("square hull has %d vertices, want 4: %v", len(h), h)
	}
}

func TestTrimOutliersAdaptive(t *testing.T) {
	// Ten requests within ~20 m of each other and one stray 300 m away:
	// the stray is under the 1.2 km cap but far outside the block's spread.
	var pts []Point
	for i := 0; i < 10; i++ {
		pts = append(pts, Point{Lat: 21.4100 + float64(i%3)*0.00006, Lon: 39.8900 + float64(i/3)*0.00006})
	}
	pts = append(pts, Point{Lat: 21.4127, Lon: 39.8900})
	if got := TrimOutliers(pts, 1200); len(got) != 10 {
		t.Errorf("kept %d points, want 10 (stray dropped)", len(got))
	}
	// A wide zone keeps its spread points (3× median rule scales with it).
	wide := []Point{
		{Lat: 21.350, Lon: 39.970}, {Lat: 21.355, Lon: 39.975}, {Lat: 21.345, Lon: 39.965},
		{Lat: 21.352, Lon: 39.968}, {Lat: 21.348, Lon: 39.972},
	}
	if got := TrimOutliers(wide, 1200); len(got) != len(wide) {
		t.Errorf("wide zone trimmed to %d, want %d", len(got), len(wide))
	}
}
