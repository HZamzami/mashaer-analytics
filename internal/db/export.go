package db

import (
	"context"
	"database/sql"

	"github.com/HZamzami/mashaer-analytics/internal/models"
)

// ExportRow is one request in the CSV export. It deliberately carries no
// personal data (no requester name/phone, reporter or free-text details).
type ExportRow struct {
	SRID                               int64
	OpenedAt, Site, Block, Zone        string
	C1AR, C1EN, C2AR, C2EN, C3AR, C3EN string
	Contractor, Source, Treat, Period  string
	Priority                           int
	RespSec, ResSec                    *int64
	RespEsc, ResEsc                    string
}

// ExportRows streams every request matching f (raw times; the "only" mode
// restricts rows, "ignore" does not blank anything — the CSV flags extremes
// instead) in opened order, newest first.
func (s *Store) ExportRows(ctx context.Context, f models.Filter, fn func(ExportRow) error) error {
	_, where, args := s.scope(ctx, f)
	return s.each(ctx, `SELECT sr_id, opened_at, site, block_name, zone_name, class1_ar, class1_en, class2_ar, class2_en,
		class3_ar, class3_en, contractor, source, treat, period, priority, response_seconds, resolution_seconds,
		response_escalation, resolution_escalation FROM tickets`+where+` ORDER BY opened_at DESC, sr_id DESC`, args, func(rows *sql.Rows) error {
		var r ExportRow
		var resp, res sql.NullInt64
		if err := rows.Scan(&r.SRID, &r.OpenedAt, &r.Site, &r.Block, &r.Zone, &r.C1AR, &r.C1EN, &r.C2AR, &r.C2EN,
			&r.C3AR, &r.C3EN, &r.Contractor, &r.Source, &r.Treat, &r.Period, &r.Priority, &resp, &res, &r.RespEsc, &r.ResEsc); err != nil {
			return err
		}
		r.RespSec, r.ResSec = iptr(resp), iptr(res)
		return fn(r)
	})
}
