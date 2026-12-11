package ingest

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/HZamzami/mashaer-analytics/internal/geo"
)

// DBTX is satisfied by *sql.DB and *sql.Tx.
type DBTX interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	PrepareContext(ctx context.Context, query string) (*sql.Stmt, error)
}

// locKey joins site and location code; "" when the ticket names no location.
func locKey(site, code string) string {
	if code == "" {
		return ""
	}
	return site + "\x1f" + code
}

// RefreshLocations rebuilds the locations table from every ticket's reported
// coordinate and sets each ticket's map position (lat, lon, geo_valid),
// geo_precision and geo_offset_m (rules: internal/geo/locate.go). It reads
// only rep_lat/rep_lon, so running it again gives the same result. Run it in
// the import transaction so the map never shows half-corrected positions.
func RefreshLocations(ctx context.Context, db DBTX) error {
	rows, err := db.QueryContext(ctx, `SELECT sr_id, site, location_code, rep_lat, rep_lon FROM tickets`)
	if err != nil {
		return err
	}
	var reports []geo.Report
	for rows.Next() {
		var r geo.Report
		var site, code string
		var lat, lon sql.NullFloat64
		if err := rows.Scan(&r.ID, &site, &code, &lat, &lon); err != nil {
			rows.Close()
			return err
		}
		r.Key = locKey(site, code)
		r.Point = geo.Point{Lon: lon.Float64, Lat: lat.Float64}
		r.Valid = lat.Valid && lon.Valid && ValidMashaerCoord(lat.Float64, lon.Float64)
		reports = append(reports, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	places, fixes := geo.Locate(reports)

	if _, err := db.ExecContext(ctx, `DELETE FROM locations`); err != nil {
		return err
	}
	ins, err := db.PrepareContext(ctx, `INSERT INTO locations(site, location_code, lat, lon, reports, support, spread_m, kind)
		VALUES (?,?,?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer ins.Close()
	for _, p := range places {
		site, code, _ := strings.Cut(p.Key, "\x1f")
		var lat, lon, spread any
		if p.Reports > 0 {
			lat, lon, spread = p.Point.Lat, p.Point.Lon, p.SpreadM
		}
		if _, err := ins.ExecContext(ctx, site, code, lat, lon, p.Reports, p.Support, spread, p.Kind); err != nil {
			return fmt.Errorf("location %q: %w", p.Key, err)
		}
	}

	upd, err := db.PrepareContext(ctx, `UPDATE tickets SET lat = ?, lon = ?, geo_valid = ?, geo_precision = ?, geo_offset_m = ? WHERE sr_id = ?`)
	if err != nil {
		return err
	}
	defer upd.Close()
	for _, f := range fixes {
		var off any
		if f.OffsetM > 0 {
			off = f.OffsetM
		}
		if _, err := upd.ExecContext(ctx, f.Point.Lat, f.Point.Lon, f.Valid, f.Precision, off, f.ID); err != nil {
			return fmt.Errorf("ticket %d: %w", f.ID, err)
		}
	}
	return nil
}
