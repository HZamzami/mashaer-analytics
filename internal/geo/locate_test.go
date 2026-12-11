package geo

import (
	"math"
	"testing"
)

var base = Point{Lon: 39.893, Lat: 21.413} // Mina

// at returns base shifted dx metres east and dy metres north.
func at(dx, dy float64) Point {
	kx := mPerDegLon * math.Cos(base.Lat*math.Pi/180)
	return Point{Lon: base.Lon + dx/kx, Lat: base.Lat + dy/mPerDegLat}
}

func reports(key string, pts ...Point) []Report {
	out := make([]Report, len(pts))
	for i, p := range pts {
		out[i] = Report{ID: int64(i + 1), Key: key, Point: p, Valid: true}
	}
	return out
}

func TestDistanceM(t *testing.T) {
	if d := DistanceM(at(0, 0), at(300, 400)); math.Abs(d-500) > 0.5 {
		t.Fatalf("DistanceM = %.2f, want 500", d)
	}
}

func TestStrayReportIsMoved(t *testing.T) {
	rs := reports("MINA|52/62", at(0, 0), at(3, 2), at(-4, 1), at(2, -3), at(1, 1), at(300, 0))
	places, fixes := Locate(rs)
	if len(places) != 1 || places[0].Kind != KindPoint || places[0].Support != 5 {
		t.Fatalf("place = %+v, want point with support 5", places)
	}
	for _, f := range fixes[:5] {
		if f.Precision != PrecConfirmed || f.Point != rs[f.ID-1].Point {
			t.Fatalf("agreeing report %d: %+v, want confirmed at its own point", f.ID, f)
		}
	}
	mv := fixes[5]
	if mv.Precision != PrecMoved || mv.Point != places[0].Point || !mv.Valid {
		t.Fatalf("stray report: %+v, want moved to %+v", mv, places[0].Point)
	}
	if mv.OffsetM < 290 || mv.OffsetM > 305 {
		t.Fatalf("offset = %.1f m, want ≈300", mv.OffsetM)
	}
}

func TestSecondClusterIsKept(t *testing.T) {
	rs := reports("MINA|X",
		at(0, 0), at(2, 0), at(0, 2), at(-2, 0), at(0, -2), at(1, 1),
		at(400, 0), at(403, 2), at(398, -1)) // three far reports that agree with each other
	_, fixes := Locate(rs)
	for _, f := range fixes[6:] {
		if f.Precision != PrecConflict || f.Point != rs[f.ID-1].Point || f.OffsetM < 390 {
			t.Fatalf("second-cluster report %d: %+v, want conflict kept as reported", f.ID, f)
		}
	}
}

func TestAreaCodeKeepsReports(t *testing.T) {
	rs := reports("MINA|MN09F&AC", at(0, 0), at(500, 0), at(0, 700), at(-600, 300))
	places, fixes := Locate(rs)
	if places[0].Kind != KindArea {
		t.Fatalf("kind = %s, want area", places[0].Kind)
	}
	for _, f := range fixes {
		if f.Precision != PrecArea || f.Point != rs[f.ID-1].Point {
			t.Fatalf("report %d: %+v, want area kept as reported", f.ID, f)
		}
	}
}

func TestTooFewReportsAreUnverified(t *testing.T) {
	// Two agree, one is far: not enough agreement to correct anything.
	rs := reports("MINA|Y", at(0, 0), at(1, 0), at(250, 0))
	places, fixes := Locate(rs)
	if places[0].Kind != KindSparse {
		t.Fatalf("kind = %s, want sparse", places[0].Kind)
	}
	for _, f := range fixes {
		if f.Precision != PrecUnverified || f.Point != rs[f.ID-1].Point {
			t.Fatalf("report %d: %+v, want unverified kept as reported", f.ID, f)
		}
	}
}

func TestInvalidPoints(t *testing.T) {
	rs := reports("MINA|Z", at(0, 0), at(1, 0), at(0, 1))
	rs = append(rs,
		Report{ID: 4, Key: "MINA|Z", Valid: false},           // placeable
		Report{ID: 5, Key: "MINA|LONELY", Valid: false},      // location has no usable report
		Report{ID: 6, Key: "", Valid: false},                 // names no location
		Report{ID: 7, Key: "", Point: at(5, 5), Valid: true}) // names no location, usable point
	places, fixes := Locate(rs)
	if fixes[3].Precision != PrecPlaced || !fixes[3].Valid || fixes[3].Point != places[1].Point {
		t.Fatalf("placeable: %+v, want placed at %+v", fixes[3], places[1].Point)
	}
	for _, f := range fixes[4:6] {
		if f.Precision != PrecMissing || f.Valid {
			t.Fatalf("report %d: %+v, want missing", f.ID, f)
		}
	}
	if fixes[6].Precision != PrecUnverified || fixes[6].Point != at(5, 5) {
		t.Fatalf("no-location report: %+v, want unverified as reported", fixes[6])
	}
	if len(places) != 2 || places[0].Key != "MINA|LONELY" || places[0].Kind != KindSparse {
		t.Fatalf("places = %+v, want sorted with a sparse MINA|LONELY", places)
	}
}
