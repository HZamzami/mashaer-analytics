// Package geo derives camp-block (المربع) polygons from ticket points.
//
// The workbook has point coordinates and block labels but no shapefiles, so
// each block's footprint is approximated as the convex hull of its ticket
// points after buffering every point by a small radius. The buffer gives
// 1–2 point blocks a visible footprint and rounds the hull's corners.
package geo

import (
	"math"
	"sort"
)

// Point is a WGS84 coordinate.
type Point struct{ Lon, Lat float64 }

// Options tune hull construction.
type Options struct {
	BufferMeters float64 // radius around each point (default 25)
	Segments     int     // vertices per buffer circle (default 16)
	MaxSpreadM   float64 // drop points farther than this from the block median (default 1200; 0 disables)
}

// DefaultOptions are the values used for /api/blocks.geojson.
var DefaultOptions = Options{BufferMeters: 25, Segments: 16, MaxSpreadM: 1200}

const (
	mPerDegLat = 110540.0
	mPerDegLon = 111320.0
)

type xy struct{ X, Y float64 }

type projection struct{ lon0, lat0, kx float64 }

func newProjection(pts []Point) projection {
	var slon, slat float64
	for _, p := range pts {
		slon += p.Lon
		slat += p.Lat
	}
	n := float64(len(pts))
	lat0 := slat / n
	return projection{lon0: slon / n, lat0: lat0, kx: mPerDegLon * math.Cos(lat0*math.Pi/180)}
}

func (pr projection) fwd(p Point) xy {
	return xy{(p.Lon - pr.lon0) * pr.kx, (p.Lat - pr.lat0) * mPerDegLat}
}

func (pr projection) inv(q xy) Point {
	return Point{Lon: q.X/pr.kx + pr.lon0, Lat: q.Y/mPerDegLat + pr.lat0}
}

func median(v []float64) float64 {
	s := append([]float64(nil), v...)
	sort.Float64s(s)
	n := len(s)
	if n%2 == 1 {
		return s[n/2]
	}
	return (s[n/2-1] + s[n/2]) / 2
}

// TrimOutliers removes points far from the component-wise median of the set:
// beyond 3× the median distance (at least 60 m) and never beyond maxM metres.
// Mis-keyed coordinates would otherwise stretch a block across its
// neighbours. It never returns an empty slice for non-empty input.
func TrimOutliers(pts []Point, maxM float64) []Point {
	if maxM <= 0 || len(pts) < 3 {
		return pts
	}
	pr := newProjection(pts)
	xs := make([]float64, len(pts))
	ys := make([]float64, len(pts))
	proj := make([]xy, len(pts))
	for i, p := range pts {
		proj[i] = pr.fwd(p)
		xs[i], ys[i] = proj[i].X, proj[i].Y
	}
	mx, my := median(xs), median(ys)
	ds := make([]float64, len(proj))
	for i, q := range proj {
		ds[i] = math.Hypot(q.X-mx, q.Y-my)
	}
	// Adaptive limit: a few mis-tagged requests should not stretch a camp
	// block across its neighbours, so keep points within 3× the block's
	// typical spread (never tighter than 60 m), capped at maxM.
	limit := math.Min(maxM, math.Max(60, 3*median(ds)))
	out := make([]Point, 0, len(pts))
	best, bestD := 0, math.Inf(1)
	for i := range proj {
		d := ds[i]
		if d <= limit {
			out = append(out, pts[i])
		}
		if d < bestD {
			best, bestD = i, d
		}
	}
	if len(out) == 0 {
		return []Point{pts[best]}
	}
	return out
}

func cross(o, a, b xy) float64 {
	return (a.X-o.X)*(b.Y-o.Y) - (a.Y-o.Y)*(b.X-o.X)
}

// convexHull returns the hull in counter-clockwise order (Andrew's monotone
// chain), without repeating the first vertex.
func convexHull(p []xy) []xy {
	if len(p) < 3 {
		return p
	}
	pts := append([]xy(nil), p...)
	sort.Slice(pts, func(i, j int) bool {
		if pts[i].X != pts[j].X {
			return pts[i].X < pts[j].X
		}
		return pts[i].Y < pts[j].Y
	})
	h := make([]xy, 0, 2*len(pts))
	for _, q := range pts { // lower
		for len(h) >= 2 && cross(h[len(h)-2], h[len(h)-1], q) <= 0 {
			h = h[:len(h)-1]
		}
		h = append(h, q)
	}
	lower := len(h) + 1
	for i := len(pts) - 2; i >= 0; i-- { // upper
		q := pts[i]
		for len(h) >= lower && cross(h[len(h)-2], h[len(h)-1], q) <= 0 {
			h = h[:len(h)-1]
		}
		h = append(h, q)
	}
	return h[:len(h)-1]
}

// BufferedHull returns a closed, counter-clockwise GeoJSON ring
// ([][2]float64{lon, lat}) enclosing every point buffered by opt.BufferMeters.
// It returns nil for empty input.
func BufferedHull(pts []Point, opt Options) [][2]float64 {
	if len(pts) == 0 {
		return nil
	}
	if opt.BufferMeters <= 0 {
		opt.BufferMeters = DefaultOptions.BufferMeters
	}
	if opt.Segments < 6 {
		opt.Segments = DefaultOptions.Segments
	}
	pts = TrimOutliers(pts, opt.MaxSpreadM)
	pr := newProjection(pts)

	// Dedupe projected points (many tickets share a signpost) to keep the
	// buffered cloud small.
	seen := map[[2]int64]bool{}
	var cloud []xy
	for _, p := range pts {
		q := pr.fwd(p)
		k := [2]int64{int64(math.Round(q.X)), int64(math.Round(q.Y))}
		if seen[k] {
			continue
		}
		seen[k] = true
		for s := 0; s < opt.Segments; s++ {
			a := 2 * math.Pi * float64(s) / float64(opt.Segments)
			cloud = append(cloud, xy{q.X + opt.BufferMeters*math.Cos(a), q.Y + opt.BufferMeters*math.Sin(a)})
		}
	}
	hull := convexHull(cloud)
	ring := make([][2]float64, 0, len(hull)+1)
	for _, q := range hull {
		p := pr.inv(q)
		ring = append(ring, [2]float64{round6(p.Lon), round6(p.Lat)})
	}
	if len(ring) > 0 {
		ring = append(ring, ring[0])
	}
	return ring
}

// Centroid returns the mean of a set of points.
func Centroid(pts []Point) Point {
	if len(pts) == 0 {
		return Point{}
	}
	var c Point
	for _, p := range pts {
		c.Lon += p.Lon
		c.Lat += p.Lat
	}
	n := float64(len(pts))
	return Point{Lon: round6(c.Lon / n), Lat: round6(c.Lat / n)}
}

func round6(f float64) float64 { return math.Round(f*1e6) / 1e6 }

// RingAreaM2 returns the planar area of a lon/lat ring in square metres
// (positive for counter-clockwise rings). Used by tests and for labeling.
func RingAreaM2(ring [][2]float64) float64 {
	if len(ring) < 4 {
		return 0
	}
	pts := make([]Point, len(ring))
	for i, c := range ring {
		pts[i] = Point{c[0], c[1]}
	}
	pr := newProjection(pts)
	var a float64
	for i := 0; i < len(ring)-1; i++ {
		p, q := pr.fwd(pts[i]), pr.fwd(pts[i+1])
		a += p.X*q.Y - q.X*p.Y
	}
	return a / 2
}
