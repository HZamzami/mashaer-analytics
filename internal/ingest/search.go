package ingest

import (
	"context"
	"database/sql"
	"strconv"
	"strings"

	"github.com/HZamzami/mashaer-analytics/internal/models"
)

// RefreshSearch fills tickets.search_norm wherever it is NULL (new or
// re-imported rows, or a database created before the column existed).
// Searchable: SR number, block, zone, contractor, categories (both
// languages), source and the request details. Never names or phones.
func RefreshSearch(ctx context.Context, db *sql.DB) error {
	rows, err := db.QueryContext(ctx, `SELECT sr_id, block_name, zone_name, contractor,
		class1_ar, class1_en, class2_ar, class2_en, class3_ar, class3_en, class4_ar, class4_en,
		source, details_ar FROM tickets WHERE search_norm IS NULL`)
	if err != nil {
		return err
	}
	type row struct {
		id   int64
		text string
	}
	var todo []row
	for rows.Next() {
		var id int64
		f := make([]sql.NullString, 13)
		ptrs := []any{&id}
		for i := range f {
			ptrs = append(ptrs, &f[i])
		}
		if err := rows.Scan(ptrs...); err != nil {
			rows.Close()
			return err
		}
		parts := []string{strconv.FormatInt(id, 10)}
		for _, s := range f {
			if s.Valid && s.String != "" {
				parts = append(parts, s.String)
			}
		}
		todo = append(todo, row{id, models.NormalizeSearch(strings.Join(parts, " | "))})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if len(todo) == 0 {
		return nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	st, err := tx.PrepareContext(ctx, `UPDATE tickets SET search_norm = ? WHERE sr_id = ?`)
	if err != nil {
		return err
	}
	defer st.Close()
	for _, r := range todo {
		if _, err := st.ExecContext(ctx, r.text, r.id); err != nil {
			return err
		}
	}
	return tx.Commit()
}
