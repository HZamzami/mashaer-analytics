package ingest

import (
	"context"
	"database/sql"
	"strconv"
	"strings"

	"github.com/HZamzami/mashaer-analytics/internal/db/gen"
	"github.com/HZamzami/mashaer-analytics/internal/models"
)

// RefreshSearch fills tickets.search_norm wherever it is NULL (new or
// re-imported rows, or a database created before the column existed).
// Searchable: SR number, block, zone, contractor, categories (both
// languages), source and the request details. Never names or phones.
func RefreshSearch(ctx context.Context, db *sql.DB) error {
	rows, err := gen.New(db).ListSearchPending(ctx)
	if err != nil || len(rows) == 0 {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := gen.New(tx)
	for _, r := range rows {
		parts := []string{strconv.FormatInt(r.SrID, 10)}
		for _, s := range []string{r.BlockName, r.ZoneName, r.Contractor,
			r.Class1Ar, r.Class1En, r.Class2Ar, r.Class2En, r.Class3Ar, r.Class3En, r.Class4Ar, r.Class4En,
			r.Source, r.DetailsAr} {
			if s != "" {
				parts = append(parts, s)
			}
		}
		norm := models.NormalizeSearch(strings.Join(parts, " | "))
		if err := q.SetSearchNorm(ctx, gen.SetSearchNormParams{SearchNorm: &norm, SrID: r.SrID}); err != nil {
			return err
		}
	}
	return tx.Commit()
}
