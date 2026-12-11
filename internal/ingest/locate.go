package ingest

import (
	"context"
	"fmt"
	"strings"

	"github.com/HZamzami/mashaer-analytics/internal/db/gen"
	"github.com/HZamzami/mashaer-analytics/internal/geo"
)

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
func RefreshLocations(ctx context.Context, db gen.DBTX) error {
	q := gen.New(db)
	rows, err := q.ListReportedPositions(ctx)
	if err != nil {
		return err
	}
	reports := make([]geo.Report, 0, len(rows))
	for _, row := range rows {
		r := geo.Report{ID: row.SrID, Key: locKey(row.Site, row.LocationCode)}
		if row.RepLat != nil {
			r.Point.Lat = *row.RepLat
		}
		if row.RepLon != nil {
			r.Point.Lon = *row.RepLon
		}
		r.Valid = row.RepLat != nil && row.RepLon != nil && ValidMashaerCoord(r.Point.Lat, r.Point.Lon)
		reports = append(reports, r)
	}

	places, fixes := geo.Locate(reports)

	if err := q.DeleteLocations(ctx); err != nil {
		return err
	}
	for _, p := range places {
		site, code, _ := strings.Cut(p.Key, "\x1f")
		loc := gen.InsertLocationParams{Site: site, LocationCode: code, Reports: int64(p.Reports), Support: int64(p.Support), Kind: p.Kind}
		if p.Reports > 0 {
			lat, lon, spread := p.Point.Lat, p.Point.Lon, p.SpreadM
			loc.Lat, loc.Lon, loc.SpreadM = &lat, &lon, &spread
		}
		if err := q.InsertLocation(ctx, loc); err != nil {
			return fmt.Errorf("location %q: %w", p.Key, err)
		}
	}

	for _, f := range fixes {
		pos := gen.SetTicketPositionParams{Lat: f.Point.Lat, Lon: f.Point.Lon, GeoValid: boolInt(f.Valid), GeoPrecision: f.Precision, SrID: f.ID}
		if f.OffsetM > 0 {
			off := f.OffsetM
			pos.GeoOffsetM = &off
		}
		if err := q.SetTicketPosition(ctx, pos); err != nil {
			return fmt.Errorf("ticket %d: %w", f.ID, err)
		}
	}
	return nil
}
