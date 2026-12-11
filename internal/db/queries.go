// Package db owns the SQLite connection, schema and every dashboard query.
// All queries are parameterized; filter clauses come from models.Filter.Where.
package db

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"sort"
	"strings"

	_ "modernc.org/sqlite"

	"github.com/HZamzami/mashaer-analytics/internal/geo"
	"github.com/HZamzami/mashaer-analytics/internal/ingest"
	"github.com/HZamzami/mashaer-analytics/internal/models"
)

//go:embed schema.sql
var schemaSQL string

// Store wraps the database handle.
type Store struct {
	DB *sql.DB
}

// Open opens (creating if needed) the SQLite database at path with WAL,
// NORMAL sync and foreign keys on, and applies the schema.
func Open(path string) (*Store, error) {
	q := url.Values{}
	for _, p := range []string{"journal_mode(WAL)", "synchronous(NORMAL)", "foreign_keys(ON)", "busy_timeout(5000)"} {
		q.Add("_pragma", p)
	}
	dsn := "file:" + path + "?" + q.Encode()
	if path == ":memory:" {
		// Shared cache so every pooled connection sees the same in-memory DB.
		dsn = "file::memory:?cache=shared&" + q.Encode()
	}
	sqlDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	if path == ":memory:" {
		sqlDB.SetMaxOpenConns(1)
	}
	if _, err := sqlDB.Exec(schemaSQL); err != nil {
		sqlDB.Close()
		return nil, fmt.Errorf("apply schema: %w", err)
	}
	if err := migrate(sqlDB); err != nil {
		sqlDB.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	return &Store{DB: sqlDB}, nil
}

// migrate brings databases created by older builds up to the current schema.
func migrate(db *sql.DB) error {
	for _, c := range []struct{ name, def string }{
		{"search_norm", "TEXT"},
		{"rep_lat", "REAL"},
		{"rep_lon", "REAL"},
		{"geo_precision", "TEXT NOT NULL DEFAULT ''"},
		{"geo_offset_m", "REAL"},
	} {
		var n int
		if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('tickets') WHERE name = ?`, c.name).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			if _, err := db.Exec(`ALTER TABLE tickets ADD COLUMN ` + c.name + ` ` + c.def); err != nil {
				return err
			}
		}
	}
	if err := migrateLocations(db); err != nil {
		return fmt.Errorf("locations: %w", err)
	}
	return ingest.RefreshSearch(context.Background(), db)
}

// migrateLocations derives map positions for rows imported before location
// correction existed (empty geo_precision): their lat/lon are still the reported
// coordinate, so it is copied to rep_lat/rep_lon first. Consensus is global,
// so any such row triggers a full rebuild.
func migrateLocations(db *sql.DB) error {
	var pending int
	if err := db.QueryRow(`SELECT COUNT(*) FROM tickets WHERE geo_precision = ''`).Scan(&pending); err != nil || pending == 0 {
		return err
	}
	ctx := context.Background()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck
	if _, err := tx.ExecContext(ctx, `UPDATE tickets SET rep_lat = lat, rep_lon = lon
		WHERE geo_precision = '' AND rep_lat IS NULL AND rep_lon IS NULL`); err != nil {
		return err
	}
	if err := ingest.RefreshLocations(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

// Close closes the database.
func (s *Store) Close() error { return s.DB.Close() }

// Count returns the number of tickets.
func (s *Store) Count(ctx context.Context) (int, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM tickets`).Scan(&n)
	return n, err
}

// Meta returns the meta key/value table.
func (s *Store) Meta(ctx context.Context) map[string]string {
	out := map[string]string{}
	rows, err := s.DB.QueryContext(ctx, `SELECT key, value FROM meta`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if rows.Scan(&k, &v) == nil {
			out[k] = v
		}
	}
	_ = rows.Err() // best effort: a partial map is still usable
	return out
}

// BenchKey formats a benchmark lookup key.
func BenchKey(key, period, party string) string { return key + "|" + period + "|" + party }

// Benchmarks returns all benchmark values keyed by BenchKey.
func (s *Store) Benchmarks(ctx context.Context) map[string]float64 {
	out := map[string]float64{}
	rows, err := s.DB.QueryContext(ctx, `SELECT key, period, party, value FROM benchmarks`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var k, p, pa string
		var v float64
		if rows.Scan(&k, &p, &pa, &v) == nil {
			out[BenchKey(k, p, pa)] = v
		}
	}
	_ = rows.Err() // best effort: a partial map is still usable
	return out
}

func ptr(n sql.NullFloat64) *float64 {
	if !n.Valid {
		return nil
	}
	v := math.Round(n.Float64*100) / 100
	return &v
}

// rawPtr is ptr without rounding (ptr's 2 decimals suit minutes, not coordinates).
func rawPtr(n sql.NullFloat64) *float64 {
	if !n.Valid {
		return nil
	}
	return &n.Float64
}

func iptr(n sql.NullInt64) *int64 {
	if !n.Valid {
		return nil
	}
	v := n.Int64
	return &v
}

// and appends an extra condition to a WHERE clause produced by Filter.Where.
func and(where, cond string) string {
	if where == "" {
		return " WHERE " + cond
	}
	return where + " AND " + cond
}

// KPIs computes the headline indicators for the filtered slice.
func (s *Store) KPIs(ctx context.Context, f models.Filter) (models.KPIs, error) {
	src, where, args := s.scope(ctx, f)
	var k models.KPIs
	var resp, res, life, kResp, eResp, kRes, eRes, csat, ces, speed sql.NullFloat64
	var first, last sql.NullString
	err := s.DB.QueryRowContext(ctx, `
SELECT COUNT(*),
       COALESCE(SUM(priority = 1), 0),
       COALESCE(SUM(geo_valid = 0), 0),
       COALESCE(SUM(geo_precision IN ('moved', 'placed')), 0),
       AVG(response_seconds) / 60.0,
       AVG(resolution_seconds) / 60.0,
       AVG(lifespan_seconds) / 60.0,
       COALESCE(100.0 * SUM(response_escalation <> '' OR resolution_escalation <> '') / NULLIF(COUNT(*), 0), 0),
       AVG(CASE WHEN treat = 'Kidana Assets'  THEN response_seconds END) / 60.0,
       AVG(CASE WHEN treat = 'External Party' THEN response_seconds END) / 60.0,
       AVG(CASE WHEN treat = 'Kidana Assets'  THEN resolution_seconds END) / 60.0,
       AVG(CASE WHEN treat = 'External Party' THEN resolution_seconds END) / 60.0,
       COALESCE(SUM(csat_score IS NOT NULL OR ces_score IS NOT NULL OR speed_score IS NOT NULL), 0),
       100.0 * SUM(csat_score  >= 4) / NULLIF(COUNT(csat_score), 0),
       100.0 * SUM(ces_score   >= 4) / NULLIF(COUNT(ces_score), 0),
       100.0 * SUM(speed_score >= 4) / NULLIF(COUNT(speed_score), 0),
       MIN(opened_at), MAX(opened_at)
FROM `+src+where, args...).Scan(
		&k.Total, &k.P1, &k.Unmapped, &k.Relocated, &resp, &res, &life, &k.EscalationPct,
		&kResp, &eResp, &kRes, &eRes, &k.SurveyN, &csat, &ces, &speed, &first, &last)
	if err != nil {
		return k, err
	}
	k.AvgResponseMin, k.AvgResolutionMin, k.AvgLifespanMin = ptr(resp), ptr(res), ptr(life)
	k.KidanaResponseMin, k.ExternalResponseMin = ptr(kResp), ptr(eResp)
	k.KidanaResolutionMin, k.ExternalResolutionMin = ptr(kRes), ptr(eRes)
	k.FirstOpened, k.LastOpened = first.String, last.String
	k.Out = f.Out
	if k.Fence, err = s.Fences(ctx, f); err != nil {
		return k, err
	}
	{
		_, w, a := s.scope(ctx, f)
		if err := s.DB.QueryRowContext(ctx, `SELECT COALESCE(SUM(response_seconds > ?),0), COALESCE(SUM(resolution_seconds > ?),0) FROM tickets`+w,
			append([]any{k.Fence.RespMin * 60, k.Fence.ResMin * 60}, a...)...).Scan(&k.ExtremeResp, &k.ExtremeRes); err != nil {
			return k, err
		}
	}

	bm := s.Benchmarks(ctx)
	k.TargetResponseMin = responseTarget(bm, f.Period)
	k.TargetResolutionMin = kidanaTarget(bm, "avg_resolution_min", f.Period, 72.97)
	for _, m := range []struct {
		col                 string
		all, kidana, extern **float64
	}{
		{"response_seconds", &k.MedianResponseMin, &k.KidanaMedianResponseMin, &k.ExternalMedianResponseMin},
		{"resolution_seconds", &k.MedianResolutionMin, &k.KidanaMedianResolutionMin, &k.ExternalMedianResolutionMin},
	} {
		all, err := s.medians(ctx, src, "''", m.col, where, args)
		if err != nil {
			return k, err
		}
		byTreat, err := s.medians(ctx, src, "treat", m.col, where, args)
		if err != nil {
			return k, err
		}
		*m.all, *m.kidana, *m.extern = mptr(all, ""), mptr(byTreat, models.TreatKidana), mptr(byTreat, models.TreatExternal)
	}
	if w, err := s.within(ctx, src, "''", where, args, k.TargetResponseMin, k.TargetResolutionMin); err != nil {
		return k, err
	} else if v, ok := w[""]; ok {
		k.ResponseWithinPct, k.ResolutionWithinPct = v[0], v[1]
	}
	k.Benchmark = map[string]float64{
		"csat": bm[BenchKey("csat", "", "")], "ces": bm[BenchKey("ces", "", "")],
		"speed": bm[BenchKey("speed", "", "")], "resolution": bm[BenchKey("resolution", "", "")],
	}
	if k.SurveyN >= models.MinSurveyN {
		k.CSATPct, k.CESPct, k.SpeedPct = csat.Float64, ces.Float64, speed.Float64
	} else {
		k.IsBenchmark = true
		k.CSATPct = 100 * k.Benchmark["csat"]
		k.CESPct = 100 * k.Benchmark["ces"]
		k.SpeedPct = 100 * k.Benchmark["speed"]
	}
	if k.Total > 0 && first.Valid && last.Valid && len(first.String) >= 10 && len(last.String) >= 10 {
		var days float64
		_ = s.DB.QueryRowContext(ctx, `SELECT julianday(date(?)) - julianday(date(?)) + 1`, last.String, first.String).Scan(&days)
		if days > 0 {
			k.DailyAvg = float64(k.Total) / days
		}
	}
	return k, nil
}

const rowCols = `sr_id, site, opened_at, class1_ar, class1_en, class2_ar, class2_en, block_name, contractor,
priority, treat, response_seconds, resolution_seconds, (response_escalation <> '' OR resolution_escalation <> ''), period`

func scanRows(rows *sql.Rows) ([]models.TicketRow, error) {
	defer rows.Close()
	var out []models.TicketRow
	for rows.Next() {
		var r models.TicketRow
		var resp, res sql.NullInt64
		if err := rows.Scan(&r.SRID, &r.Site, &r.OpenedAt, &r.Class1AR, &r.Class1EN, &r.Class2AR, &r.Class2EN,
			&r.BlockName, &r.Contractor, &r.Priority, &r.Treat, &resp, &res, &r.Escalated, &r.Period); err != nil {
			return nil, err
		}
		r.ResponseSeconds, r.ResolutionSeconds = iptr(resp), iptr(res)
		out = append(out, r)
	}
	return out, rows.Err()
}

// Tickets returns one sorted page of the filtered ticket table.
func (s *Store) Tickets(ctx context.Context, f models.Filter, pageSize int) (models.TicketPage, error) {
	_, where, args := s.scope(ctx, f)
	p := models.TicketPage{Page: f.Page, PageSize: pageSize}
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM tickets`+where, args...).Scan(&p.Total); err != nil {
		return p, err
	}
	if p.Page > p.Pages() {
		p.Page = p.Pages()
	}
	col := models.SortColumns[f.Sort]
	dir := "DESC"
	if !f.Desc {
		dir = "ASC"
	}
	q := fmt.Sprintf(`SELECT %s FROM tickets%s ORDER BY %s IS NULL, %s %s, sr_id DESC LIMIT ? OFFSET ?`,
		rowCols, where, col, col, dir)
	rows, err := s.DB.QueryContext(ctx, q, append(args, pageSize, (p.Page-1)*pageSize)...)
	if err != nil {
		return p, err
	}
	p.Rows, err = scanRows(rows)
	return p, err
}

// Ticket loads one service request; sql.ErrNoRows when absent.
func (s *Store) Ticket(ctx context.Context, id int64) (models.Ticket, error) {
	var t models.Ticket
	var statusDate, dispatched, resolved, surveyAt sql.NullString
	var resp, res, life, csat, ces, speed sql.NullInt64
	var repLat, repLon, offset sql.NullFloat64
	err := s.DB.QueryRowContext(ctx, `
SELECT sr_id, site, source, status, status_desc, status_date, class1_ar, class1_en, class2_ar, class2_en,
       class3_ar, class3_en, class4_ar, class4_en, work_zone, location_code, block_name, zone_name, asset_id,
       requestor_phone, contract_code, contractor, reported_name, reported_by, response_seconds,
       response_escalation, resolution_seconds, resolution_escalation, reporting_entity, details_ar,
       lat, lon, geo_valid, priority, external_ticket_id, handling_party_ar, treat, opened_at,
       dispatched_at, resolved_at, lifespan_seconds, period, csat_score, ces_score, speed_score, survey_at,
       rep_lat, rep_lon, geo_precision, geo_offset_m,
       COALESCE((SELECT reports FROM locations l WHERE l.site = tickets.site AND l.location_code = tickets.location_code), 0),
       COALESCE((SELECT support FROM locations l WHERE l.site = tickets.site AND l.location_code = tickets.location_code), 0)
FROM tickets WHERE sr_id = ?`, id).Scan(
		&t.SRID, &t.Site, &t.Source, &t.Status, &t.StatusDesc, &statusDate, &t.Class1AR, &t.Class1EN,
		&t.Class2AR, &t.Class2EN, &t.Class3AR, &t.Class3EN, &t.Class4AR, &t.Class4EN, &t.WorkZone,
		&t.LocationCode, &t.BlockName, &t.ZoneName, &t.AssetID, &t.RequestorPhone, &t.ContractCode,
		&t.Contractor, &t.ReportedName, &t.ReportedBy, &resp, &t.ResponseEscalation, &res,
		&t.ResolutionEscalation, &t.ReportingEntity, &t.DetailsAR, &t.Lat, &t.Lon, &t.GeoValid,
		&t.Priority, &t.ExternalTicketID, &t.HandlingPartyAR, &t.Treat, &t.OpenedAt, &dispatched,
		&resolved, &life, &t.Period, &csat, &ces, &speed, &surveyAt,
		&repLat, &repLon, &t.GeoPrecision, &offset, &t.LocReports, &t.LocSupport)
	if err != nil {
		return t, err
	}
	t.RepLat, t.RepLon, t.GeoOffsetM = rawPtr(repLat), rawPtr(repLon), rawPtr(offset)
	t.StatusDate, t.DispatchedAt, t.ResolvedAt, t.SurveyAt = statusDate.String, dispatched.String, resolved.String, surveyAt.String
	t.ResponseSeconds, t.ResolutionSeconds, t.LifespanSeconds = iptr(resp), iptr(res), iptr(life)
	t.CSAT, t.CES, t.Speed = iptr(csat), iptr(ces), iptr(speed)
	return t, nil
}

func namedCounts(ctx context.Context, db *sql.DB, q string, args ...any) ([]models.NamedCount, error) {
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.NamedCount
	for rows.Next() {
		var n models.NamedCount
		if err := rows.Scan(&n.AR, &n.EN, &n.Count); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// Block aggregates one camp block (site + block name) within the filter.
func (s *Store) Block(ctx context.Context, f models.Filter, site, block string) (models.BlockDetail, error) {
	f.Site = "" // the block's own site wins
	src, where, args := s.scope(ctx, f)
	where = and(where, "site = ? AND block_name = ?")
	args = append(args, site, block)

	d := models.BlockDetail{Site: site, Block: block, ByPeriod: map[string]int{}}
	var resp, res, csat sql.NullFloat64
	var zone sql.NullString
	err := s.DB.QueryRowContext(ctx, `
SELECT COUNT(*), COALESCE(SUM(priority = 1), 0), AVG(response_seconds) / 60.0, AVG(resolution_seconds) / 60.0,
       COALESCE(100.0 * SUM(response_escalation <> '' OR resolution_escalation <> '') / NULLIF(COUNT(*), 0), 0),
       100.0 * SUM(csat_score >= 4) / NULLIF(COUNT(csat_score), 0),
       (SELECT zone_name FROM tickets t2 WHERE t2.site = ? AND t2.block_name = ? AND zone_name <> ''
        GROUP BY zone_name ORDER BY COUNT(*) DESC LIMIT 1)
FROM `+src+where, append([]any{site, block}, args...)...).Scan(
		&d.Total, &d.P1, &resp, &res, &d.EscalationPct, &csat, &zone)
	if err != nil {
		return d, err
	}
	d.AvgResponseMin, d.AvgResolutionMin, d.CSATPct, d.Zone = ptr(resp), ptr(res), ptr(csat), zone.String
	if m, err := s.medians(ctx, src, "''", "response_seconds", where, args); err == nil {
		d.MedianResponseMin = mptr(m, "")
	}
	if m, err := s.medians(ctx, src, "''", "resolution_seconds", where, args); err == nil {
		d.MedianResolutionMin = mptr(m, "")
	}

	rows, err := s.DB.QueryContext(ctx, `SELECT period, COUNT(*) FROM `+src+where+` GROUP BY period`, args...)
	if err != nil {
		return d, err
	}
	for rows.Next() {
		var p string
		var n int
		if rows.Scan(&p, &n) == nil {
			d.ByPeriod[p] = n
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return d, err
	}

	if d.TopIssues, err = namedCounts(ctx, s.DB, `SELECT MAX(class2_ar), class2_en, COUNT(*) FROM `+src+
		and(where, "class2_en <> ''")+` GROUP BY class2_en ORDER BY COUNT(*) DESC LIMIT 5`, args...); err != nil {
		return d, err
	}
	if d.Contractors, err = namedCounts(ctx, s.DB, `SELECT contractor, contractor, COUNT(*) FROM `+src+
		and(where, "contractor <> ''")+` GROUP BY contractor ORDER BY COUNT(*) DESC LIMIT 5`, args...); err != nil {
		return d, err
	}
	r, err := s.DB.QueryContext(ctx, `SELECT `+rowCols+` FROM tickets`+where+` ORDER BY opened_at DESC LIMIT 8`, args...)
	if err != nil {
		return d, err
	}
	d.Recent, err = scanRows(r)
	return d, err
}

// CategorySlots returns the three most frequent Class1 categories across the
// whole dataset. Colour slots follow the entity, not the filtered rank, so a
// filter never repaints a category.
func (s *Store) CategorySlots(ctx context.Context) ([]models.Option, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT class1_en, MAX(class1_ar), COUNT(*) FROM tickets
		WHERE class1_en <> '' GROUP BY class1_en ORDER BY COUNT(*) DESC, class1_en LIMIT 3`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.Option
	for rows.Next() {
		var o models.Option
		if err := rows.Scan(&o.Value, &o.AR, &o.Count); err != nil {
			return nil, err
		}
		o.EN = o.Value
		out = append(out, o)
	}
	return out, rows.Err()
}

// ---------------------------------------------------------------- GeoJSON

type fc struct {
	Type     string    `json:"type"`
	Features []feature `json:"features"`
	Meta     any       `json:"meta,omitempty"`
}

type feature struct {
	Type       string         `json:"type"`
	ID         int64          `json:"id"`
	Geometry   geometry       `json:"geometry"`
	Properties map[string]any `json:"properties"`
}

type geometry struct {
	Type        string `json:"type"`
	Coordinates any    `json:"coordinates"`
}

func minutes(n sql.NullInt64) any {
	if !n.Valid {
		return nil
	}
	return math.Round(float64(n.Int64)/6) / 10 // 0.1 min precision
}

// TicketsGeoJSON returns mapped tickets in the filter as a FeatureCollection.
// Properties are kept terse to keep the payload small:
// p priority, cat colour slot (0–2, 3 = other), rs/rv response/resolution
// minutes, e escalated, per period.
func (s *Store) TicketsGeoJSON(ctx context.Context, f models.Filter) ([]byte, error) {
	slots, err := s.CategorySlots(ctx)
	if err != nil {
		return nil, err
	}
	slotOf := map[string]int{}
	for i, o := range slots {
		slotOf[o.Value] = i
	}
	_, where, args := s.scope(ctx, f)
	rows, err := s.DB.QueryContext(ctx, `SELECT sr_id, lon, lat, priority, class1_en, response_seconds,
		resolution_seconds, (response_escalation <> '' OR resolution_escalation <> ''), period,
		geo_precision, geo_offset_m, rep_lon, rep_lat
		FROM tickets`+and(where, "geo_valid = 1"), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := fc{Type: "FeatureCollection", Features: []feature{}}
	var delays []float64
	for rows.Next() {
		var id int64
		var lon, lat float64
		var prio int
		var c1, per string
		var esc bool
		var rs, rv sql.NullInt64
		var prec string
		var off, rlon, rlat sql.NullFloat64
		if err := rows.Scan(&id, &lon, &lat, &prio, &c1, &rs, &rv, &esc, &per, &prec, &off, &rlon, &rlat); err != nil {
			return nil, err
		}
		cat, ok := slotOf[c1]
		if !ok {
			cat = 3
		}
		e := 0
		if esc {
			e = 1
		}
		if rv.Valid {
			delays = append(delays, float64(rv.Int64)/60)
		}
		props := map[string]any{"id": id, "p": prio, "cat": cat, "rs": minutes(rs), "rv": minutes(rv), "e": e, "per": per}
		// g: location precision when not "confirmed"; for moved tickets also
		// the reported point (rl) and the distance moved (off, metres).
		if prec != geo.PrecConfirmed && prec != "" {
			props["g"] = prec
		}
		if off.Valid {
			props["off"] = math.Round(off.Float64)
		}
		if prec == geo.PrecMoved && rlon.Valid && rlat.Valid {
			props["rl"] = [2]float64{math.Round(rlon.Float64*1e6) / 1e6, math.Round(rlat.Float64*1e6) / 1e6}
		}
		out.Features = append(out.Features, feature{
			Type: "Feature", ID: id,
			Geometry:   geometry{Type: "Point", Coordinates: [2]float64{math.Round(lon*1e6) / 1e6, math.Round(lat*1e6) / 1e6}},
			Properties: props,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// p95 resolution delay normalizes the "delay" heatmap weight client-side.
	p95 := 0.0
	if len(delays) > 0 {
		sort.Float64s(delays)
		p95 = delays[int(math.Min(float64(len(delays)-1), math.Floor(0.95*float64(len(delays)))))]
	}
	cats := make([]map[string]string, 0, 4)
	for _, o := range slots {
		cats = append(cats, map[string]string{"en": o.EN, "ar": o.AR})
	}
	out.Meta = map[string]any{"count": len(out.Features), "p95ResolutionMin": math.Round(p95*10) / 10, "categories": cats}
	return json.Marshal(out)
}

// kidanaTarget picks the Kidana benchmark (key avg_response_min or
// avg_resolution_min) for the filter's phase, falling back to the whole
// Readiness+Operation figure.
func kidanaTarget(bm map[string]float64, key, period string, def float64) float64 {
	switch period {
	case models.PeriodOperation, models.PeriodReadiness:
		if v, ok := bm[BenchKey(key, period, "Kidana")]; ok {
			return v
		}
	}
	if v, ok := bm[BenchKey(key, "All", "Kidana")]; ok {
		return v
	}
	return def
}

func responseTarget(bm map[string]float64, period string) float64 {
	return kidanaTarget(bm, "avg_response_min", period, 6.75)
}

type blockKey struct{ site, block string }

// BlocksGeoJSON builds buffered convex-hull polygons per (site, block) with
// aggregated properties.
func (s *Store) BlocksGeoJSON(ctx context.Context, f models.Filter) ([]byte, error) {
	src, where, args := s.scope(ctx, f)
	w := and(where, "geo_valid = 1 AND block_name <> ''")

	type agg struct {
		zone                 string
		count, p1            int
		resp, res, esc, csat sql.NullFloat64
		topAR, topEN         string
		pts                  []geo.Point
	}
	blocks := map[blockKey]*agg{}
	var order []blockKey

	rows, err := s.DB.QueryContext(ctx, `
SELECT site, block_name, MAX(zone_name), COUNT(*), COALESCE(SUM(priority = 1), 0),
       AVG(response_seconds) / 60.0, AVG(resolution_seconds) / 60.0,
       100.0 * SUM(response_escalation <> '' OR resolution_escalation <> '') / COUNT(*),
       100.0 * SUM(csat_score >= 4) / NULLIF(COUNT(csat_score), 0)
FROM `+src+w+` GROUP BY site, block_name ORDER BY site, block_name`, args...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		a := &agg{}
		var k blockKey
		if err := rows.Scan(&k.site, &k.block, &a.zone, &a.count, &a.p1, &a.resp, &a.res, &a.esc, &a.csat); err != nil {
			rows.Close()
			return nil, err
		}
		blocks[k] = a
		order = append(order, k)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Top issue per block (Class2), via window function.
	rows, err = s.DB.QueryContext(ctx, `
SELECT site, block_name, ar, en FROM (
  SELECT site, block_name, MAX(class2_ar) AS ar, class2_en AS en,
         ROW_NUMBER() OVER (PARTITION BY site, block_name ORDER BY COUNT(*) DESC, class2_en) AS rn
  FROM `+src+and(w, "class2_en <> ''")+` GROUP BY site, block_name, class2_en
) WHERE rn = 1`, args...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var k blockKey
		var ar, en string
		if rows.Scan(&k.site, &k.block, &ar, &en) == nil {
			if a := blocks[k]; a != nil {
				a.topAR, a.topEN = ar, en
			}
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	rows, err = s.DB.QueryContext(ctx, `SELECT site, block_name, lon, lat FROM `+src+w, args...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var k blockKey
		var p geo.Point
		if rows.Scan(&k.site, &k.block, &p.Lon, &p.Lat) == nil {
			if a := blocks[k]; a != nil {
				a.pts = append(a.pts, p)
			}
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	target := responseTarget(s.Benchmarks(ctx), f.Period)
	out := fc{Type: "FeatureCollection", Features: []feature{}}
	blockMed, err := s.medians(ctx, src, "site || '|' || block_name", "response_seconds", w, args)
	if err != nil {
		return nil, err
	}
	blockWithin, err := s.within(ctx, src, "site || '|' || block_name", w, args, target, 1e9)
	if err != nil {
		return nil, err
	}
	maxCount := 0
	for i, k := range order {
		a := blocks[k]
		ring := geo.BufferedHull(a.pts, geo.DefaultOptions)
		if len(ring) < 4 {
			continue
		}
		if a.count > maxCount {
			maxCount = a.count
		}
		c := geo.Centroid(a.pts)
		props := map[string]any{
			"site": k.site, "block": k.block, "zone": a.zone,
			"ticket_count": a.count, "p1_count": a.p1,
			"avg_response_min": nullable(a.resp), "avg_resolution_min": nullable(a.res),
			"escalation_pct": nullable(a.esc), "csat_pct": nullable(a.csat),
			"top_issue_ar": a.topAR, "top_issue_en": a.topEN,
			"cx": c.Lon, "cy": c.Lat,
		}
		if med, ok := blockMed[k.site+"|"+k.block]; ok {
			props["med_response_min"] = med
			props["resp_delta_min"] = math.Round((med-target)*100) / 100
		}
		if wv := blockWithin[k.site+"|"+k.block][0]; wv != nil {
			props["resp_within_pct"] = *wv
		}
		out.Features = append(out.Features, feature{
			Type: "Feature", ID: int64(i + 1),
			Geometry:   geometry{Type: "Polygon", Coordinates: [][][2]float64{ring}},
			Properties: props,
		})
	}
	out.Meta = map[string]any{"count": len(out.Features), "maxCount": maxCount, "responseTargetMin": target}
	return json.Marshal(out)
}

func nullable(n sql.NullFloat64) any {
	if !n.Valid {
		return nil
	}
	return math.Round(n.Float64*100) / 100
}

// ---------------------------------------------------------------- filter options

func (s *Store) options(ctx context.Context, f models.Filter, valCol, arCol string) ([]models.Option, error) {
	_, where, args := s.scope(ctx, f)
	rows, err := s.DB.QueryContext(ctx, fmt.Sprintf(`SELECT %s, MAX(%s), COUNT(*) FROM tickets%s
		GROUP BY %s ORDER BY COUNT(*) DESC, %s LIMIT 200`, valCol, arCol, and(where, valCol+" <> ''"), valCol, valCol), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.Option
	for rows.Next() {
		var o models.Option
		if err := rows.Scan(&o.Value, &o.AR, &o.Count); err != nil {
			return nil, err
		}
		o.EN = o.Value
		out = append(out, o)
	}
	return out, rows.Err()
}

// FilterOptions returns cascading select options for the current filter.
// Each list ignores its own field (and the class levels beneath it) so the
// user can always switch to a sibling value.
func (s *Store) FilterOptions(ctx context.Context, f models.Filter) (models.FilterOptions, error) {
	var o models.FilterOptions
	var err error
	g := f
	g.C1, g.C2, g.C3, g.C4 = "", "", "", ""
	if o.Class1, err = s.options(ctx, g, "class1_en", "class1_ar"); err != nil {
		return o, err
	}
	g.C1 = f.C1
	if f.C1 != "" || f.C2 != "" {
		if o.Class2, err = s.options(ctx, g, "class2_en", "class2_ar"); err != nil {
			return o, err
		}
	}
	g.C2 = f.C2
	if f.C2 != "" || f.C3 != "" {
		if o.Class3, err = s.options(ctx, g, "class3_en", "class3_ar"); err != nil {
			return o, err
		}
	}
	g.C3 = f.C3
	if f.C3 != "" || f.C4 != "" {
		if o.Class4, err = s.options(ctx, g, "class4_en", "class4_ar"); err != nil {
			return o, err
		}
	}
	h := f
	h.Contractor = ""
	if o.Contractors, err = s.options(ctx, h, "contractor", "contractor"); err != nil {
		return o, err
	}
	h = f
	h.Source = ""
	if o.Sources, err = s.options(ctx, h, "source", "source"); err != nil {
		return o, err
	}
	return o, nil
}

// ---------------------------------------------------------------- charts

// Charts assembles the analytics strip and the timeline brush.
func (s *Store) Charts(ctx context.Context, f models.Filter) (models.ChartData, error) {
	cd := models.ChartData{
		Lang: f.Lang,
		Phase: models.PhaseBounds{
			ReadinessStart: models.ReadinessStart.Format("2006-01-02"),
			OperationStart: models.OperationStart.Format("2006-01-02"),
			OperationEnd:   models.OperationEnd.Format("2006-01-02"),
			Arafah:         models.ArafahDay.Format("2006-01-02"),
		},
	}
	ar := f.Lang == "ar"
	{
		bm := s.Benchmarks(ctx)
		cd.Targets = models.Targets{
			ResponseMin:   responseTarget(bm, f.Period),
			ResolutionMin: kidanaTarget(bm, "avg_resolution_min", f.Period, 72.97),
		}
	}

	// Timeline: whole season for context (ignores date & phase filters).
	tf := f
	tf.From, tf.To, tf.Period = "", "", ""
	src, where, args := s.scope(ctx, tf)
	rows, err := s.DB.QueryContext(ctx, `SELECT substr(opened_at, 1, 10) d, COUNT(*), COALESCE(SUM(priority = 1), 0)
		FROM `+src+where+` GROUP BY d ORDER BY d`, args...)
	if err != nil {
		return cd, err
	}
	for rows.Next() {
		var p models.DailyPoint
		if rows.Scan(&p.Date, &p.Count, &p.P1) == nil {
			cd.Daily = append(cd.Daily, p)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return cd, err
	}

	// Pareto by Class2 — ranked bars, the tail folded into "Other".
	src, where, args = s.scope(ctx, f)
	rows, err = s.DB.QueryContext(ctx, `SELECT class2_en, MAX(class2_ar), COUNT(*) FROM `+src+
		and(where, "class2_en <> ''")+` GROUP BY class2_en ORDER BY COUNT(*) DESC, class2_en`, args...)
	if err != nil {
		return cd, err
	}
	var all []models.ParetoBar
	total := 0
	for rows.Next() {
		var en, arl string
		var n int
		if rows.Scan(&en, &arl, &n) == nil {
			lbl := en
			if ar && arl != "" {
				lbl = arl
			}
			all = append(all, models.ParetoBar{Label: lbl, Key: en, Count: n})
			total += n
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return cd, err
	}
	// Show categories until the cumulative share crosses 80%, plus a few
	// after it so the cut is visible — between 8 and 15 bars.
	topN, run := len(all), 0
	for i, b := range all {
		run += b.Count
		if total > 0 && float64(run) >= 0.8*float64(total) {
			topN = i + 1 + 3
			break
		}
	}
	topN = max(8, min(15, topN))
	if len(all) > topN {
		other := 0
		for _, b := range all[topN:] {
			other += b.Count
		}
		lbl := "Other"
		if ar {
			lbl = "أخرى"
		}
		all = append(all[:topN], models.ParetoBar{Label: lbl, Key: "", Count: other})
	}
	cum := 0
	crossed := false
	for i := range all {
		cum += all[i].Count
		if total > 0 {
			all[i].CumPct = math.Round(1000*float64(cum)/float64(total)) / 10
		}
		if !crossed && all[i].Key != "" {
			all[i].VitalFew = true
			if all[i].CumPct >= 80 {
				crossed = true
			}
		}
	}
	cd.Pareto = all

	// Contractor comparison — top 10 by volume.
	rows, err = s.DB.QueryContext(ctx, `SELECT contractor, COUNT(*), AVG(response_seconds) / 60.0, AVG(resolution_seconds) / 60.0,
		100.0 * SUM(response_escalation <> '' OR resolution_escalation <> '') / COUNT(*)
		FROM `+src+and(where, "contractor <> ''")+` GROUP BY contractor ORDER BY COUNT(*) DESC LIMIT 10`, args...)
	if err != nil {
		return cd, err
	}
	for rows.Next() {
		var c models.ContractorSLA
		var resp, res sql.NullFloat64
		if rows.Scan(&c.Name, &c.Count, &resp, &res, &c.EscalationPct) == nil {
			c.ResponseAvgMin, c.ResolutionAvgMin = ptr(resp), ptr(res)
			c.EscalationPct = math.Round(c.EscalationPct*10) / 10
			cd.Contractor = append(cd.Contractor, c)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return cd, err
	}
	{
		cw := and(where, "contractor <> ''")
		mr, err := s.medians(ctx, src, "contractor", "response_seconds", cw, args)
		if err != nil {
			return cd, err
		}
		ms, err := s.medians(ctx, src, "contractor", "resolution_seconds", cw, args)
		if err != nil {
			return cd, err
		}
		wi, err := s.within(ctx, src, "contractor", cw, args, cd.Targets.ResponseMin, cd.Targets.ResolutionMin)
		if err != nil {
			return cd, err
		}
		for i := range cd.Contractor {
			n := cd.Contractor[i].Name
			cd.Contractor[i].ResponseMin, cd.Contractor[i].ResolutionMin = mptr(mr, n), mptr(ms, n)
			cd.Contractor[i].ResponseWithinPct, cd.Contractor[i].ResolutionWithinPct = wi[n][0], wi[n][1]
		}
	}

	// Readiness vs Season — actuals ignore the phase/date filter so both phases show.
	pf := f
	pf.Period, pf.From, pf.To, pf.Treat = "", "", "", ""
	src, where, args = s.scope(ctx, pf)
	bm := s.Benchmarks(ctx)
	pmResp, err := s.medians(ctx, src, "period || '|' || treat", "response_seconds", where, args)
	if err != nil {
		return cd, err
	}
	pmRes, err := s.medians(ctx, src, "period || '|' || treat", "resolution_seconds", where, args)
	if err != nil {
		return cd, err
	}
	for _, per := range []string{models.PeriodReadiness, models.PeriodOperation} {
		for _, party := range []struct{ name, treat string }{{"Kidana", models.TreatKidana}, {"External", models.TreatExternal}} {
			pc := models.PhaseCompare{Period: per, Party: party.name}
			var resp, res sql.NullFloat64
			w := and(where, "period = ? AND treat = ?")
			if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*), AVG(response_seconds) / 60.0, AVG(resolution_seconds) / 60.0
				FROM `+src+w, append(append([]any{}, args...), per, party.treat)...).Scan(&pc.Count, &resp, &res); err != nil {
				return cd, err
			}
			pc.ResponseMin, pc.ResolutionMin = ptr(resp), ptr(res)
			pc.ResponseMedianMin, pc.ResolutionMedianMin = mptr(pmResp, per+"|"+party.treat), mptr(pmRes, per+"|"+party.treat)
			if v, ok := bm[BenchKey("avg_response_min", per, party.name)]; ok {
				pc.BenchmarkResponseMin = &v
			}
			if v, ok := bm[BenchKey("avg_resolution_min", per, party.name)]; ok {
				pc.BenchmarkResolutionMin = &v
			}
			cd.Phases = append(cd.Phases, pc)
		}
	}
	return cd, nil
}

// TrimLabel shortens long contractor names for chart axes.
func TrimLabel(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n-1]) + "…"
}

// SiteCounts returns ticket counts per site for the filter with its own site
// constraint removed ("" key = all sites), for the site tabs.
func (s *Store) SiteCounts(ctx context.Context, f models.Filter) (map[string]int, error) {
	f.Site = ""
	src, where, args := s.scope(ctx, f)
	rows, err := s.DB.QueryContext(ctx, `SELECT site, COUNT(*) FROM `+src+where+` GROUP BY site`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{"": 0}
	for rows.Next() {
		var site string
		var n int
		if err := rows.Scan(&site, &n); err != nil {
			return nil, err
		}
		out[site] = n
		out[""] += n
	}
	return out, rows.Err()
}

// BlockSite returns the site where a block name occurs most often ("" if none).
func (s *Store) BlockSite(ctx context.Context, block string) string {
	var site string
	_ = s.DB.QueryRowContext(ctx, `SELECT site FROM tickets WHERE block_name = ? GROUP BY site ORDER BY COUNT(*) DESC LIMIT 1`, block).Scan(&site)
	return site
}
