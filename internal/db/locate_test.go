package db_test

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/HZamzami/mashaer-analytics/internal/db"
	"github.com/HZamzami/mashaer-analytics/internal/ingest"
	"github.com/HZamzami/mashaer-analytics/internal/models"
)

// Location precision on the real workbook. Expected counts were computed
// independently (Python, sqlite3) with the rules in internal/geo/locate.go.
var wantPrecision = map[string]int{
	"confirmed": 4147, "unverified": 2143, "area": 1273, "moved": 156, "conflict": 21, "missing": 7,
}

func precisionCounts(t *testing.T, s *db.Store) map[string]int {
	t.Helper()
	rows, err := s.DB.Query(`SELECT geo_precision, COUNT(*) FROM tickets GROUP BY geo_precision`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	got := map[string]int{}
	for rows.Next() {
		var p string
		var n int
		if err := rows.Scan(&p, &n); err != nil {
			t.Fatal(err)
		}
		got[p] = n
	}
	return got
}

func checkPrecision(t *testing.T, s *db.Store) {
	t.Helper()
	got := precisionCounts(t, s)
	if len(got) != len(wantPrecision) {
		t.Fatalf("precision counts = %v, want %v", got, wantPrecision)
	}
	for k, v := range wantPrecision {
		if got[k] != v {
			t.Fatalf("precision counts = %v, want %v", got, wantPrecision)
		}
	}
}

func TestLocationCorrectionRealData(t *testing.T) {
	s := realStore(t)
	ctx := context.Background()
	checkPrecision(t, s)

	k, err := s.KPIs(ctx, models.Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if k.Relocated != 156 || k.Unmapped != 7 {
		t.Fatalf("relocated = %d, unmapped = %d; want 156, 7", k.Relocated, k.Unmapped)
	}

	// A moved ticket keeps its reported coordinate verbatim (not rounded).
	tk, err := s.Ticket(ctx, 59319)
	if err != nil {
		t.Fatal(err)
	}
	if tk.GeoPrecision != "moved" || tk.RepLat == nil || tk.RepLon == nil ||
		*tk.RepLat != 21.404731 || *tk.RepLon != 39.8956 {
		t.Fatalf("ticket 59319 reported = %v,%v precision %q", tk.RepLat, tk.RepLon, tk.GeoPrecision)
	}
	if tk.GeoOffsetM == nil || math.Abs(*tk.GeoOffsetM-152.25) > 0.5 || tk.LocReports != 11 {
		t.Fatalf("ticket 59319 offset = %v, reports = %d", tk.GeoOffsetM, tk.LocReports)
	}
	if tk.Lat == *tk.RepLat && tk.Lon == *tk.RepLon {
		t.Fatal("ticket 59319 map position equals its reported one")
	}

	// Rebuilding derives everything from rep_lat/rep_lon: same result again.
	if err := ingest.RefreshLocations(ctx, s.DB); err != nil {
		t.Fatal(err)
	}
	checkPrecision(t, s)
}

// A database written before location correction (no rep_* columns filled,
// empty geo_precision) is upgraded on Open to the same positions.
func TestLocationMigration(t *testing.T) {
	s := realStore(t)
	path := filepath.Join(t.TempDir(), "legacy.db")
	if _, err := s.DB.Exec(`VACUUM INTO ?`, path); err != nil {
		t.Fatal(err)
	}
	legacy, err := db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := legacy.DB.Exec(`UPDATE tickets SET lat = COALESCE(rep_lat, 0), lon = COALESCE(rep_lon, 0),
		geo_valid = (geo_precision <> 'missing'), geo_precision = '', geo_offset_m = NULL, rep_lat = NULL, rep_lon = NULL`); err != nil {
		t.Fatal(err)
	}
	if _, err := legacy.DB.Exec(`DELETE FROM locations`); err != nil {
		t.Fatal(err)
	}
	_ = legacy.Close()

	upgraded, err := db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = upgraded.Close() }()
	checkPrecision(t, upgraded)
	var n int
	if err := upgraded.DB.QueryRow(`SELECT COUNT(*) FROM locations WHERE kind = 'point'`).Scan(&n); err != nil || n != 661 {
		t.Fatalf("point locations = %d (%v), want 661", n, err)
	}
	_ = os.Remove(path)
}
