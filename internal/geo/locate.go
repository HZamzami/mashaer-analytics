package geo

import (
	"math"
	"sort"
)

// Location correction.
//
// A ticket's workbook coordinate is where the report was made, which is not
// always where the problem is. Every ticket also names its location (site +
// location code), and most codes are reported many times. Where those reports
// agree on one spot, that consensus is a better position than a lone report
// far away from it. So, per location:
//
//   - The consensus point is the median of its reports, refined to the median
//     of the reports within AgreeRadiusM of it (robust to the outliers it
//     exists to catch).
//   - A location is point-like when at least MinSupport reports agree and half
//     of all its reports sit within PointSpreadM. Others name an area or a
//     network (spread out), or have too few reports to tell (sparse).
//   - In a point-like location, a report within AgreeRadiusM keeps its own
//     coordinate (it agrees, and may be more precise than the median). A
//     report farther away is moved to the consensus, unless MinSupport
//     far-off reports agree with each other: then the code likely covers a
//     second real place and the report is kept, marked disputed.
//   - A ticket with no usable coordinate is placed at the consensus of a
//     point-like location.
//
// Everything else keeps its reported coordinate. Each ticket records which
// rule applied (its precision), so no position changes silently.

const (
	AgreeRadiusM = 75.0 // reports this close to the consensus agree with it
	PointSpreadM = 40.0 // point-like: half the reports are within this
	MinSupport   = 3    // agreeing reports needed to trust a consensus
)

// Location kinds, by how a location's reports cluster.
const (
	KindPoint  = "point"  // reports agree on one spot
	KindArea   = "area"   // reports spread out: the code names an area or a network
	KindSparse = "sparse" // too few reports to tell
)

// Precision says how a ticket's map position relates to its reported one.
const (
	PrecConfirmed  = "confirmed"  // reported point agrees with the location's consensus
	PrecMoved      = "moved"      // reported point was far off: moved to the consensus
	PrecPlaced     = "placed"     // no usable reported point: placed at the consensus
	PrecConflict   = "conflict"   // far off but backed by other far reports: kept as reported
	PrecArea       = "area"       // area-wide location: kept as reported
	PrecUnverified = "unverified" // too few reports to cross-check: kept as reported
	PrecMissing    = "missing"    // no usable point and nothing to place it by
)

// Report is one ticket's reported position.
type Report struct {
	ID    int64
	Key   string // location identity (site + code); "" when the ticket names none
	Point Point
	Valid bool // Point is usable (inside the Mashaer)
}

// Place is a location's consensus.
type Place struct {
	Key     string
	Point   Point   // consensus point (zero when Reports == 0)
	Reports int     // usable reports
	Support int     // usable reports within AgreeRadiusM of Point
	SpreadM float64 // median distance of the reports from Point
	Kind    string
}

// Fix is a ticket's resolved map position.
type Fix struct {
	ID        int64
	Point     Point
	Valid     bool
	Precision string
	OffsetM   float64 // reported point → consensus, for moved and conflict (else 0)
}

// DistanceM is the equirectangular distance in metres: well under 1% error
// over the few kilometres of the Mashaer.
func DistanceM(a, b Point) float64 {
	kx := mPerDegLon * math.Cos((a.Lat+b.Lat)/2*math.Pi/180)
	return math.Hypot((a.Lon-b.Lon)*kx, (a.Lat-b.Lat)*mPerDegLat)
}

func medianPoint(pts []Point) Point {
	lons := make([]float64, len(pts))
	lats := make([]float64, len(pts))
	for i, p := range pts {
		lons[i], lats[i] = p.Lon, p.Lat
	}
	return Point{Lon: median(lons), Lat: median(lats)}
}

// Consensus derives a location's place from its usable reports.
func Consensus(key string, pts []Point) Place {
	pl := Place{Key: key, Reports: len(pts), Kind: KindSparse}
	if len(pts) == 0 {
		return pl
	}
	c := medianPoint(pts)
	var in []Point
	for _, p := range pts {
		if DistanceM(p, c) <= AgreeRadiusM {
			in = append(in, p)
		}
	}
	if len(in) > 0 {
		c = medianPoint(in)
	}
	d := make([]float64, len(pts))
	for i, p := range pts {
		d[i] = DistanceM(p, c)
		if d[i] <= AgreeRadiusM {
			pl.Support++
		}
	}
	pl.Point, pl.SpreadM = c, median(d)
	switch {
	case pl.Support >= MinSupport && pl.SpreadM <= PointSpreadM:
		pl.Kind = KindPoint
	case pl.Reports >= MinSupport && pl.SpreadM > PointSpreadM:
		pl.Kind = KindArea
	}
	return pl
}

// Locate builds every location's consensus and resolves each report's map
// position. Places come back sorted by key; fixes in input order.
func Locate(reports []Report) ([]Place, []Fix) {
	byKey := map[string][]Point{}
	for _, r := range reports {
		if r.Key == "" {
			continue
		}
		if _, ok := byKey[r.Key]; !ok {
			byKey[r.Key] = nil // a location with no usable report still gets a (sparse) place
		}
		if r.Valid {
			byKey[r.Key] = append(byKey[r.Key], r.Point)
		}
	}
	places := make([]Place, 0, len(byKey))
	idx := make(map[string]int, len(byKey))
	keys := make([]string, 0, len(byKey))
	for k := range byKey {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		idx[k] = len(places)
		places = append(places, Consensus(k, byKey[k]))
	}

	// Far-off reports per point-like location, to tell a lone stray report
	// from a second cluster.
	far := map[string][]Point{}
	for _, r := range reports {
		if i, ok := idx[r.Key]; ok && r.Valid && places[i].Kind == KindPoint &&
			DistanceM(r.Point, places[i].Point) > AgreeRadiusM {
			far[r.Key] = append(far[r.Key], r.Point)
		}
	}

	fixes := make([]Fix, len(reports))
	for n, r := range reports {
		f := Fix{ID: r.ID, Point: r.Point, Valid: r.Valid}
		i, ok := idx[r.Key]
		switch {
		case !ok || places[i].Kind == KindSparse:
			f.Precision = PrecUnverified
		case places[i].Kind == KindArea:
			f.Precision = PrecArea
		case !r.Valid: // point-like location
			f.Point, f.Valid, f.Precision = places[i].Point, true, PrecPlaced
		default:
			pl := places[i]
			d := DistanceM(r.Point, pl.Point)
			switch {
			case d <= AgreeRadiusM:
				f.Precision = PrecConfirmed
			case backed(r.Point, far[r.Key]):
				f.Precision, f.OffsetM = PrecConflict, d
			default:
				f.Point, f.Precision, f.OffsetM = pl.Point, PrecMoved, d
			}
		}
		if !f.Valid {
			f.Precision = PrecMissing
		}
		fixes[n] = f
	}
	return places, fixes
}

// backed reports whether at least MinSupport far-off reports (p included)
// lie within AgreeRadiusM of p.
func backed(p Point, far []Point) bool {
	n := 0
	for _, q := range far {
		if DistanceM(p, q) <= AgreeRadiusM {
			n++
		}
	}
	return n >= MinSupport
}
