package db

import (
	"context"
	"database/sql"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/HZamzami/mashaer-analytics/internal/models"
)

// Extreme durations ("outliers").
//
// Response/resolution times are log-normal-ish: most requests take minutes,
// a few stay open for days. The automatic fence is Tukey's rule on the log
// scale — Q3 + 1.5·IQR of ln(1+minutes) — computed over the whole season (not
// the filtered slice) so the threshold does not move while people filter.
// On the raw scale Tukey would flag ~14% of response times, far too many to
// call extreme; on the log scale it flags ~3% (response) and ~6% (resolution).
//
// Filter.Out decides what happens to times above the fence:
//   - "" (default)  everything included;
//   - "ignore"      the time is treated as missing in every time statistic
//     (median, mean, % within target) — the request itself still counts;
//   - "only"        only requests with an extreme response or resolution time.

// Fences is models.Fences (thresholds + season-wide counts).
type Fences = models.Fences

type fenceCache struct {
	mu   sync.Mutex
	key  string
	auto Fences
	cols string
}

var fences sync.Map // *Store → *fenceCache

func (s *Store) fc() *fenceCache {
	v, _ := fences.LoadOrStore(s, &fenceCache{})
	return v.(*fenceCache)
}

// Fences returns the thresholds for f.Fence ("" = automatic).
func (s *Store) Fences(ctx context.Context, f models.Filter) (Fences, error) {
	if m, ok := models.FencePresets[f.Fence]; ok {
		fs := Fences{RespMin: m, ResMin: m}
		err := s.DB.QueryRowContext(ctx, `SELECT COALESCE(SUM(response_seconds > ?),0), COALESCE(SUM(resolution_seconds > ?),0) FROM tickets`,
			m*60, m*60).Scan(&fs.RespN, &fs.ResN)
		return fs, err
	}
	c := s.fc()
	var key string
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) || '|' || COALESCE(MAX(imported_at),'') ||
		'|' || COALESCE((SELECT value FROM meta WHERE key = 'last_import_at'),'') FROM tickets`).Scan(&key); err != nil {
		return Fences{}, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.key == key {
		return c.auto, nil
	}
	fs := Fences{Auto: true}
	for _, m := range []struct {
		col string
		min *float64
		n   *int
	}{{"response_seconds", &fs.RespMin, &fs.RespN}, {"resolution_seconds", &fs.ResMin, &fs.ResN}} {
		var v []float64
		err := s.each(ctx, `SELECT `+m.col+` / 60.0 FROM tickets WHERE `+m.col+` IS NOT NULL`, nil, func(rows *sql.Rows) error {
			var x float64
			if err := rows.Scan(&x); err != nil {
				return err
			}
			v = append(v, x)
			return nil
		})
		if err != nil {
			return fs, err
		}
		*m.min, *m.n = logTukey(v)
	}
	c.key, c.auto = key, fs
	return fs, nil
}

// logTukey returns the upper fence (minutes, rounded) of ln(1+x) and the
// number of values above it. Fewer than 20 values → no fence (+Inf).
func logTukey(v []float64) (float64, int) {
	if len(v) < 20 {
		return math.Inf(1), 0
	}
	sort.Float64s(v)
	n := len(v)
	q1, q3 := math.Log1p(v[n/4]), math.Log1p(v[3*n/4])
	fence := math.Round(math.Expm1(q3 + 1.5*(q3-q1)))
	above := n - sort.Search(n, func(i int) bool { return v[i] > fence })
	return fence, above
}

// columns lists tickets' columns once (for the "ignore" projection).
func (s *Store) columns(ctx context.Context) (string, error) {
	c := s.fc()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cols != "" {
		return c.cols, nil
	}
	var cols []string
	err := s.each(ctx, `SELECT name FROM pragma_table_info('tickets') ORDER BY cid`, nil, func(rows *sql.Rows) error {
		var n string
		if err := rows.Scan(&n); err != nil {
			return err
		}
		cols = append(cols, n)
		return nil
	})
	if err != nil {
		return "", err
	}
	c.cols = strings.Join(cols, ",")
	return c.cols, nil
}

// scope returns the row source (the tickets table, or a projection that
// blanks extreme durations) plus the WHERE clause for f. Every filtered
// query reads FROM src so all views agree on the outlier treatment. If the
// fences cannot be computed it falls back to plain filtering.
func (s *Store) scope(ctx context.Context, f models.Filter) (src, where string, args []any) {
	src = "tickets"
	where, args = f.Where()
	if f.Out == "" {
		return
	}
	fs, err := s.Fences(ctx, f)
	if err != nil || math.IsInf(fs.RespMin, 0) {
		return
	}
	switch f.Out {
	case models.OutOnly:
		where = and(where, "(response_seconds > ? OR resolution_seconds > ?)")
		args = append(args, fs.RespMin*60, fs.ResMin*60)
	case models.OutIgnore:
		cols, err := s.columns(ctx)
		if err != nil {
			return
		}
		// Fences are server-computed numbers, safe to inline.
		r, x := num(fs.RespMin*60), num(fs.ResMin*60)
		var proj []string
		for _, c := range strings.Split(cols, ",") {
			switch c {
			case "response_seconds":
				c = "CASE WHEN response_seconds > " + r + " THEN NULL ELSE response_seconds END AS response_seconds"
			case "resolution_seconds":
				c = "CASE WHEN resolution_seconds > " + x + " THEN NULL ELSE resolution_seconds END AS resolution_seconds"
			case "lifespan_seconds":
				c = "CASE WHEN resolution_seconds > " + x + " THEN NULL ELSE lifespan_seconds END AS lifespan_seconds"
			}
			proj = append(proj, c)
		}
		src = "(SELECT " + strings.Join(proj, ", ") + " FROM tickets) tickets"
	}
	return
}

func num(f float64) string { return strconv.FormatFloat(f, 'f', 0, 64) }
