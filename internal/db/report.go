package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"

	"github.com/HZamzami/mashaer-analytics/internal/models"
)

// escalated is the shared definition of an escalated request (matches KPIs).
const escalated = `(response_escalation <> '' OR resolution_escalation <> '')`

// each runs q and calls scan for every row.
func (s *Store) each(ctx context.Context, q string, args []any, scan func(*sql.Rows) error) error {
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

func pct(n, d int) float64 {
	if d == 0 {
		return 0
	}
	return math.Round(1000*float64(n)/float64(d)) / 10
}

// median of seconds, returned in minutes.
func medianMin(v []int64) *float64 {
	if len(v) == 0 {
		return nil
	}
	var m float64
	if len(v)%2 == 1 {
		m = float64(v[len(v)/2])
	} else {
		m = float64(v[len(v)/2-1]+v[len(v)/2]) / 2
	}
	m = math.Round(m/60*100) / 100
	return &m
}

// Report gathers every aggregation the printable report shows for filter f.
// No personal fields (requestor phone/name, reported-by) are selected.
func (s *Store) Report(ctx context.Context, f models.Filter) (models.Report, error) {
	r := models.Report{Filter: f}
	var err error
	if r.KPIs, err = s.KPIs(ctx, f); err != nil {
		return r, fmt.Errorf("kpis: %w", err)
	}
	if r.Charts, err = s.Charts(ctx, f); err != nil {
		return r, fmt.Errorf("charts: %w", err)
	}
	src, where, args := s.scope(ctx, f)
	total := r.KPIs.Total
	steps := []struct {
		name string
		fn   func() error
	}{
		{"range", func() error {
			var first, last sql.NullString
			if err := s.DB.QueryRowContext(ctx, `SELECT MIN(substr(opened_at,1,10)), MAX(substr(opened_at,1,10)) FROM `+src+where, args...).Scan(&first, &last); err != nil {
				return err
			}
			r.FirstDay, r.LastDay = first.String, last.String
			return s.DB.QueryRowContext(ctx, `SELECT substr(opened_at,1,10) d, COUNT(*), COALESCE(SUM(priority = 1),0) FROM `+src+where+
				` GROUP BY d ORDER BY COUNT(*) DESC, d LIMIT 1`, args...).Scan(&r.PeakDay.Date, &r.PeakDay.Count, &r.PeakDay.P1)
		}},
		{"phases", func() error { return s.reportPhases(ctx, src, where, args, &r) }},
		{"sites", func() error { return s.reportSites(ctx, src, where, args, total, &r) }},
		{"blocks", func() error { return s.reportBlocks(ctx, src, where, args, &r) }},
		{"categories", func() error { return s.reportCategories(ctx, src, where, args, total, &r) }},
		{"contractors", func() error { return s.reportContractors(ctx, src, where, args, &r) }},
		{"escalation", func() error { return s.reportEscalation(ctx, src, where, args, &r) }},
		{"channels", func() error { return s.reportChannels(ctx, src, where, args, total, &r) }},
		{"hours", func() error { return s.reportHours(ctx, src, where, args, &r) }},
		{"slowest", func() error { return s.reportSlowest(ctx, src, where, args, &r) }},
		{"quality", func() error { return s.reportQuality(ctx, src, where, args, &r) }},
		{"medians", func() error { return s.reportMedians(ctx, src, where, args, &r) }},
	}
	for _, st := range steps {
		if err := st.fn(); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return r, fmt.Errorf("report %s: %w", st.name, err)
		}
	}
	return r, nil
}

func (s *Store) reportPhases(ctx context.Context, src, where string, args []any, r *models.Report) error {
	byPeriod := map[string]*models.PhaseRow{}
	err := s.each(ctx, `SELECT period, COUNT(*), COUNT(DISTINCT substr(opened_at,1,10)), COALESCE(SUM(priority = 1),0),
		AVG(response_seconds)/60.0, AVG(resolution_seconds)/60.0, COALESCE(SUM(`+escalated+`),0)
		FROM `+src+where+` GROUP BY period`, args, func(rows *sql.Rows) error {
		var p models.PhaseRow
		var p1, esc int
		var resp, res sql.NullFloat64
		if err := rows.Scan(&p.Period, &p.Count, &p.Days, &p1, &resp, &res, &esc); err != nil {
			return err
		}
		p.P1Pct, p.EscPct = pct(p1, p.Count), pct(esc, p.Count)
		p.RespAvg, p.ResAvg = ptr(resp), ptr(res)
		if p.Days > 0 {
			p.PerDay = math.Round(10*float64(p.Count)/float64(p.Days)) / 10
		}
		byPeriod[p.Period] = &p
		return nil
	})
	if err != nil {
		return err
	}
	// Medians (SQLite has no MEDIAN): fetch the sorted seconds per phase.
	for _, col := range []string{"response_seconds", "resolution_seconds"} {
		vals := map[string][]int64{}
		err := s.each(ctx, `SELECT period, `+col+` FROM `+src+and(where, col+" IS NOT NULL")+` ORDER BY period, `+col, args, func(rows *sql.Rows) error {
			var p string
			var v int64
			if err := rows.Scan(&p, &v); err != nil {
				return err
			}
			vals[p] = append(vals[p], v)
			return nil
		})
		if err != nil {
			return err
		}
		for p, v := range vals {
			if row := byPeriod[p]; row != nil {
				if col == "response_seconds" {
					row.RespMedian = medianMin(v)
				} else {
					row.ResMedian = medianMin(v)
				}
			}
		}
	}
	for _, p := range models.Periods {
		if row := byPeriod[p]; row != nil {
			r.Phases = append(r.Phases, *row)
		}
	}
	return nil
}

func (s *Store) reportSites(ctx context.Context, src, where string, args []any, total int, r *models.Report) error {
	bySite := map[string]*models.SiteRow{}
	err := s.each(ctx, `SELECT site, COUNT(*), COALESCE(SUM(priority = 1),0), AVG(response_seconds)/60.0, AVG(resolution_seconds)/60.0,
		COALESCE(SUM(`+escalated+`),0) FROM `+src+where+` GROUP BY site`, args, func(rows *sql.Rows) error {
		var x models.SiteRow
		var esc int
		var resp, res sql.NullFloat64
		if err := rows.Scan(&x.Site, &x.Count, &x.P1, &resp, &res, &esc); err != nil {
			return err
		}
		x.Share, x.EscPct = pct(x.Count, total), pct(esc, x.Count)
		x.RespAvg, x.ResAvg = ptr(resp), ptr(res)
		bySite[x.Site] = &x
		return nil
	})
	if err != nil {
		return err
	}
	err = s.each(ctx, `SELECT site, class2_ar, class2_en FROM (
		SELECT site, MAX(class2_ar) class2_ar, class2_en, ROW_NUMBER() OVER (PARTITION BY site ORDER BY COUNT(*) DESC, class2_en) rn
		FROM `+src+and(where, "class2_en <> ''")+` GROUP BY site, class2_en) WHERE rn = 1`, args, func(rows *sql.Rows) error {
		var site, ar, en string
		if err := rows.Scan(&site, &ar, &en); err != nil {
			return err
		}
		if x := bySite[site]; x != nil {
			x.TopAR, x.TopEN = ar, en
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, site := range models.Sites {
		if x := bySite[site]; x != nil {
			r.Sites = append(r.Sites, *x)
		}
	}
	return nil
}

func (s *Store) reportBlocks(ctx context.Context, src, where string, args []any, r *models.Report) error {
	return s.each(ctx, `WITH b AS (
		SELECT site, block_name, MAX(zone_name) zone, COUNT(*) n, COALESCE(SUM(priority = 1),0) p1,
			AVG(response_seconds)/60.0 resp, AVG(resolution_seconds)/60.0 res, COALESCE(SUM(`+escalated+`),0) esc
		FROM `+src+and(where, "block_name <> ''")+` GROUP BY site, block_name ORDER BY n DESC, block_name LIMIT 15),
	t AS (
		SELECT site, block_name, class2_ar, class2_en, ROW_NUMBER() OVER (PARTITION BY site, block_name ORDER BY COUNT(*) DESC, class2_en) rn
		FROM `+src+and(where, "block_name <> '' AND class2_en <> ''")+` GROUP BY site, block_name, class2_en)
	SELECT b.site, b.block_name, b.zone, b.n, b.p1, b.resp, b.res, b.esc, COALESCE(t.class2_ar,''), COALESCE(t.class2_en,'')
	FROM b LEFT JOIN t ON t.site = b.site AND t.block_name = b.block_name AND t.rn = 1
	ORDER BY b.n DESC, b.block_name`, append(append([]any{}, args...), args...), func(rows *sql.Rows) error {
		var x models.BlockRow
		var esc int
		var resp, res sql.NullFloat64
		if err := rows.Scan(&x.Site, &x.Block, &x.Zone, &x.Count, &x.P1, &resp, &res, &esc, &x.TopAR, &x.TopEN); err != nil {
			return err
		}
		x.RespAvg, x.ResAvg, x.EscPct = ptr(resp), ptr(res), pct(esc, x.Count)
		r.Blocks = append(r.Blocks, x)
		return nil
	})
}

func (s *Store) reportCategories(ctx context.Context, src, where string, args []any, total int, r *models.Report) error {
	cum := 0
	return s.each(ctx, `SELECT MAX(class2_ar), class2_en, COUNT(*), COALESCE(SUM(priority = 1),0), AVG(resolution_seconds)/60.0
		FROM `+src+and(where, "class2_en <> ''")+` GROUP BY class2_en ORDER BY COUNT(*) DESC, class2_en LIMIT 15`, args, func(rows *sql.Rows) error {
		var x models.CategoryRow
		var p1 int
		var res sql.NullFloat64
		if err := rows.Scan(&x.AR, &x.EN, &x.Count, &p1, &res); err != nil {
			return err
		}
		cum += x.Count
		x.Share, x.CumPct, x.P1Pct, x.ResAvg = pct(x.Count, total), pct(cum, total), pct(p1, x.Count), ptr(res)
		r.Categories = append(r.Categories, x)
		return nil
	})
}

func (s *Store) reportContractors(ctx context.Context, src, where string, args []any, r *models.Report) error {
	return s.each(ctx, `SELECT contractor, COUNT(*), COALESCE(SUM(priority = 1),0), AVG(response_seconds)/60.0, AVG(resolution_seconds)/60.0,
		COALESCE(SUM(`+escalated+`),0) FROM `+src+and(where, "contractor <> ''")+
		` GROUP BY contractor ORDER BY COUNT(*) DESC, contractor LIMIT 15`, args, func(rows *sql.Rows) error {
		var x models.ContractorRow
		var esc int
		var resp, res sql.NullFloat64
		if err := rows.Scan(&x.Name, &x.Count, &x.P1, &resp, &res, &esc); err != nil {
			return err
		}
		x.RespAvg, x.ResAvg, x.EscPct = ptr(resp), ptr(res), pct(esc, x.Count)
		r.Contractors = append(r.Contractors, x)
		return nil
	})
}

func (s *Store) reportEscalation(ctx context.Context, src, where string, args []any, r *models.Report) error {
	err := s.each(ctx, `SELECT response_escalation, resolution_escalation, COUNT(*) FROM `+src+where+
		` GROUP BY response_escalation, resolution_escalation`, args, func(rows *sql.Rows) error {
		var a, b string
		var n int
		if err := rows.Scan(&a, &b, &n); err != nil {
			return err
		}
		r.Ladder.Response[models.EscalationLevel(a)] += n
		r.Ladder.Resolution[models.EscalationLevel(b)] += n
		return nil
	})
	if err != nil {
		return err
	}
	rate := func(col string, out *[]models.RateRow) error {
		return s.each(ctx, `SELECT `+col+`, COUNT(*), COALESCE(SUM(`+escalated+`),0) FROM `+src+and(where, col+" <> ''")+
			` GROUP BY `+col+` ORDER BY COUNT(*) DESC`, args, func(rows *sql.Rows) error {
			var x models.RateRow
			var esc int
			if err := rows.Scan(&x.Key, &x.Count, &esc); err != nil {
				return err
			}
			x.EscPct = pct(esc, x.Count)
			*out = append(*out, x)
			return nil
		})
	}
	if err := rate("site", &r.EscBySite); err != nil {
		return err
	}
	return rate("treat", &r.EscByParty)
}

func (s *Store) reportChannels(ctx context.Context, src, where string, args []any, total int, r *models.Report) error {
	err := s.each(ctx, `SELECT source, COUNT(*), AVG(response_seconds)/60.0 FROM `+src+and(where, "source <> ''")+
		` GROUP BY source ORDER BY COUNT(*) DESC LIMIT 8`, args, func(rows *sql.Rows) error {
		var x models.RateRow
		var resp sql.NullFloat64
		if err := rows.Scan(&x.Key, &x.Count, &resp); err != nil {
			return err
		}
		x.Share, x.RespAvg = pct(x.Count, total), ptr(resp)
		r.Sources = append(r.Sources, x)
		return nil
	})
	if err != nil {
		return err
	}
	return s.each(ctx, `SELECT priority, COUNT(*), AVG(response_seconds)/60.0, AVG(resolution_seconds)/60.0 FROM `+src+where+
		` GROUP BY priority ORDER BY priority`, args, func(rows *sql.Rows) error {
		var x models.RateRow
		var p int
		var resp, res sql.NullFloat64
		if err := rows.Scan(&p, &x.Count, &resp, &res); err != nil {
			return err
		}
		x.Key = fmt.Sprint(p)
		x.Share, x.RespAvg, x.ResAvg = pct(x.Count, total), ptr(resp), ptr(res)
		r.Priority = append(r.Priority, x)
		return nil
	})
}

// reportHours builds a date × hour grid over the last (up to) 14 days of
// the slice — the Operation days for an unfiltered report.
func (s *Store) reportHours(ctx context.Context, src, where string, args []any, r *models.Report) error {
	var dates []string
	err := s.each(ctx, `SELECT DISTINCT substr(opened_at,1,10) d FROM `+src+where+` ORDER BY d DESC LIMIT 14`, args, func(rows *sql.Rows) error {
		var d string
		if err := rows.Scan(&d); err != nil {
			return err
		}
		dates = append([]string{d}, dates...)
		return nil
	})
	if err != nil || len(dates) == 0 {
		return err
	}
	idx := map[string]int{}
	for i, d := range dates {
		idx[d] = i
	}
	r.Hours.Dates = dates
	r.Hours.Counts = make([][24]int, len(dates))
	return s.each(ctx, `SELECT substr(opened_at,1,10), CAST(substr(opened_at,12,2) AS INTEGER), COUNT(*) FROM `+src+
		and(where, "opened_at >= ?")+` GROUP BY 1, 2`, append(append([]any{}, args...), dates[0]+" 00:00:00"), func(rows *sql.Rows) error {
		var d string
		var h, n int
		if err := rows.Scan(&d, &h, &n); err != nil {
			return err
		}
		i, ok := idx[d]
		if !ok || h < 0 || h > 23 {
			return nil
		}
		r.Hours.Counts[i][h] = n
		if n > r.Hours.Max {
			r.Hours.Max = n
			r.Hours.Peak.Date, r.Hours.Peak.Hour, r.Hours.Peak.Count = d, h, n
		}
		return nil
	})
}

func (s *Store) reportSlowest(ctx context.Context, src, where string, args []any, r *models.Report) error {
	return s.each(ctx, `SELECT sr_id, opened_at, site, block_name, class2_ar, class2_en, contractor, priority, response_seconds, resolution_seconds
		FROM `+src+and(where, "resolution_seconds IS NOT NULL")+` ORDER BY resolution_seconds DESC, sr_id LIMIT 15`, args, func(rows *sql.Rows) error {
		var x models.SlowRow
		var resp, res sql.NullInt64
		if err := rows.Scan(&x.SRID, &x.OpenedAt, &x.Site, &x.Block, &x.CatAR, &x.CatEN, &x.Contractor, &x.Priority, &resp, &res); err != nil {
			return err
		}
		x.RespSec, x.ResSec = iptr(resp), iptr(res)
		r.Slowest = append(r.Slowest, x)
		return nil
	})
}

func (s *Store) reportQuality(ctx context.Context, src, where string, args []any, r *models.Report) error {
	q := &r.Quality
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(geo_valid = 0),0), COALESCE(SUM(response_seconds IS NULL),0),
		COALESCE(SUM(resolution_seconds IS NULL),0), COALESCE(SUM(block_name = ''),0) FROM tickets`+where, args...).
		Scan(&q.Total, &q.Unmapped, &q.NoResponse, &q.NoResolution, &q.NoBlock); err != nil {
		return err
	}
	m := s.Meta(ctx)
	q.Source, q.ImportedAt = m["last_import_source"], m["last_import_at"]
	return nil
}

// reportMedians adds medians and within-target shares to the grouped tables:
// times are right-skewed, so these — not the means — carry the comparison
// with targets (see median.go).
func (s *Store) reportMedians(ctx context.Context, src, where string, args []any, r *models.Report) error {
	rt, st := r.KPIs.TargetResponseMin, r.KPIs.TargetResolutionMin
	type grouped struct {
		resp, res map[string]float64
		within    map[string][2]*float64
	}
	load := func(group, w string) (g grouped, err error) {
		if g.resp, err = s.medians(ctx, src, group, "response_seconds", w, args); err != nil {
			return
		}
		if g.res, err = s.medians(ctx, src, group, "resolution_seconds", w, args); err != nil {
			return
		}
		g.within, err = s.within(ctx, src, group, w, args, rt, st)
		return
	}
	g, err := load("period", where)
	if err != nil {
		return err
	}
	for i := range r.Phases {
		w := g.within[r.Phases[i].Period]
		r.Phases[i].RespWithin, r.Phases[i].ResWithin = w[0], w[1]
	}
	if g, err = load("site", where); err != nil {
		return err
	}
	for i := range r.Sites {
		k := r.Sites[i].Site
		r.Sites[i].RespMed, r.Sites[i].ResMed = mptr(g.resp, k), mptr(g.res, k)
		r.Sites[i].RespWithin, r.Sites[i].ResWithin = g.within[k][0], g.within[k][1]
	}
	if g, err = load("site || '|' || block_name", and(where, "block_name <> ''")); err != nil {
		return err
	}
	for i := range r.Blocks {
		k := r.Blocks[i].Site + "|" + r.Blocks[i].Block
		r.Blocks[i].RespMed, r.Blocks[i].ResMed = mptr(g.resp, k), mptr(g.res, k)
		r.Blocks[i].RespWithin, r.Blocks[i].ResWithin = g.within[k][0], g.within[k][1]
		_ = s.DB.QueryRowContext(ctx, `SELECT COALESCE(AVG(lon),0), COALESCE(AVG(lat),0) FROM `+src+
			and(where, "site = ? AND block_name = ? AND geo_valid = 1"), append(append([]any{}, args...), r.Blocks[i].Site, r.Blocks[i].Block)...).
			Scan(&r.Blocks[i].Lon, &r.Blocks[i].Lat)
	}
	if g, err = load("contractor", and(where, "contractor <> ''")); err != nil {
		return err
	}
	for i := range r.Contractors {
		k := r.Contractors[i].Name
		r.Contractors[i].RespMed, r.Contractors[i].ResMed = mptr(g.resp, k), mptr(g.res, k)
		r.Contractors[i].RespWithin, r.Contractors[i].ResWithin = g.within[k][0], g.within[k][1]
	}
	cm, err := s.medians(ctx, src, "class2_en", "resolution_seconds", and(where, "class2_en <> ''"), args)
	if err != nil {
		return err
	}
	for i := range r.Categories {
		r.Categories[i].ResMed = mptr(cm, r.Categories[i].EN)
	}
	return nil
}
