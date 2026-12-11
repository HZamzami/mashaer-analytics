package db

import (
	"context"
	"database/sql"
	"math"
)

// Response and resolution times are heavily right-skewed: a few requests
// stay open for days and drag the mean to hours while the typical request is
// handled in minutes (season median response 12 min vs mean 353 min). The
// dashboard therefore compares the MEDIAN with targets and reports the share
// handled within target; the mean stays visible as a secondary figure.

// medians returns the median of col (seconds) in minutes per group, where
// group is a SQL expression yielding text (a constant empty string gives
// one overall value under the key "").
// SQLite has no MEDIAN(), so it picks the middle row(s) with window functions.
func (s *Store) medians(ctx context.Context, src, group, col, where string, args []any) (map[string]float64, error) {
	q := `WITH r AS (
		SELECT ` + group + ` AS g, ` + col + ` AS v,
		       ROW_NUMBER() OVER (PARTITION BY ` + group + ` ORDER BY ` + col + `) AS rn,
		       COUNT(*)     OVER (PARTITION BY ` + group + `) AS n
		FROM ` + src + and(where, col+" IS NOT NULL") + `)
	SELECT g, AVG(v) / 60.0 FROM r WHERE rn IN ((n + 1) / 2, (n + 2) / 2) GROUP BY g`
	out := map[string]float64{}
	err := s.each(ctx, q, args, func(rows *sql.Rows) error {
		var g sql.NullString
		var m float64
		if err := rows.Scan(&g, &m); err != nil {
			return err
		}
		out[g.String] = math.Round(m*100) / 100
		return nil
	})
	return out, err
}

// within returns, per group, the % of requests whose response / resolution
// time is at or under the given targets (minutes). Requests without a time
// are excluded from the denominator.
func (s *Store) within(ctx context.Context, src, group, where string, args []any, respTarget, resTarget float64) (map[string][2]*float64, error) {
	q := `SELECT ` + group + `,
		100.0 * SUM(response_seconds   <= ?) / NULLIF(COUNT(response_seconds), 0),
		100.0 * SUM(resolution_seconds <= ?) / NULLIF(COUNT(resolution_seconds), 0)
		FROM ` + src + where + ` GROUP BY 1`
	a := append([]any{respTarget * 60, resTarget * 60}, args...)
	out := map[string][2]*float64{}
	err := s.each(ctx, q, a, func(rows *sql.Rows) error {
		var g sql.NullString
		var r1, r2 sql.NullFloat64
		if err := rows.Scan(&g, &r1, &r2); err != nil {
			return err
		}
		out[g.String] = [2]*float64{round1(r1), round1(r2)}
		return nil
	})
	return out, err
}

func round1(n sql.NullFloat64) *float64 {
	if !n.Valid {
		return nil
	}
	v := math.Round(n.Float64*10) / 10
	return &v
}

func mptr(m map[string]float64, k string) *float64 {
	v, ok := m[k]
	if !ok {
		return nil
	}
	return &v
}
