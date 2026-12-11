package db_test

import (
	"context"
	"math"
	"testing"

	"github.com/HZamzami/mashaer-analytics/internal/models"
)

// Expected values were computed independently (Python, sqlite3) from the
// same workbook.
func TestOutliersRealData(t *testing.T) {
	s := realStore(t)
	ctx := context.Background()

	fs, err := s.Fences(ctx, models.Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if !fs.Auto || fs.RespMin != 2217 || fs.ResMin != 2968 || fs.RespN != 163 || fs.ResN != 497 {
		t.Fatalf("auto fences = %+v", fs)
	}

	all, err := s.KPIs(ctx, models.Filter{})
	if err != nil {
		t.Fatal(err)
	}
	ign, err := s.KPIs(ctx, models.Filter{Out: models.OutIgnore})
	if err != nil {
		t.Fatal(err)
	}
	if ign.Total != all.Total || ign.P1 != all.P1 || ign.EscalationPct != all.EscalationPct {
		t.Errorf("ignore must keep every request: total %d vs %d", ign.Total, all.Total)
	}
	if v := *ign.MedianResponseMin; v != 10 {
		t.Errorf("ignored median response = %v, want 10", v)
	}
	if v := *ign.MedianResolutionMin; v != 25.12 {
		t.Errorf("ignored median resolution = %v, want 25.12", v)
	}
	if v := *ign.ResponseWithinPct; v != 43.9 {
		t.Errorf("ignored within = %v, want 43.9", v)
	}
	if v := *ign.AvgResponseMin; math.Abs(v-80.4) > 0.05 {
		t.Errorf("ignored mean response = %v, want 80.4", v)
	}
	if *all.MedianResponseMin != 12 || *all.ResponseWithinPct != 42.7 {
		t.Errorf("default must be untouched: %v / %v", *all.MedianResponseMin, *all.ResponseWithinPct)
	}

	only, err := s.KPIs(ctx, models.Filter{Out: models.OutOnly})
	if err != nil {
		t.Fatal(err)
	}
	if only.Total != 651 {
		t.Errorf("only extremes = %d, want 651", only.Total)
	}
	only24, err := s.KPIs(ctx, models.Filter{Out: models.OutOnly, Fence: "24h"})
	if err != nil {
		t.Fatal(err)
	}
	if only24.Total != 893 {
		t.Errorf("only extremes over 24h = %d, want 893", only24.Total)
	}
	f24, _ := s.Fences(ctx, models.Filter{Fence: "24h"})
	if f24.Auto || f24.RespMin != 1440 {
		t.Errorf("24h fence = %+v", f24)
	}

	// Every view built on the same scope agrees.
	ch, err := s.Charts(ctx, models.Filter{Out: models.OutIgnore})
	if err != nil {
		t.Fatal(err)
	}
	if len(ch.Contractor) == 0 || ch.Contractor[0].ResponseMin == nil {
		t.Fatal("charts lost contractor medians under ignore")
	}
	r, err := s.Report(ctx, models.Filter{Out: models.OutIgnore, Lang: "en"})
	if err != nil {
		t.Fatal(err)
	}
	if *r.KPIs.MedianResponseMin != 10 {
		t.Errorf("report KPIs ignore median = %v", *r.KPIs.MedianResponseMin)
	}
	page, err := s.Tickets(ctx, models.Filter{Out: models.OutOnly, Sort: "response", Desc: true}, 25)
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 651 || page.Rows[0].ResponseSeconds == nil || float64(*page.Rows[0].ResponseSeconds) <= 2217*60 {
		t.Errorf("table under only: total %d", page.Total)
	}
}

func TestSearchRealData(t *testing.T) {
	s := realStore(t)
	ctx := context.Background()
	for q, want := range map[string]int{
		"مكيف":       412,
		"اسعاف":      10,
		"إسعاف":      10, // hamza folded
		"تسريب مياه": 1701,
		"AIR":        26, // case-insensitive
		"%":          0,  // wildcard escaped, not "everything"
		"44718":      1,
	} {
		k, err := s.KPIs(ctx, models.Filter{Q: q})
		if err != nil {
			t.Fatal(err)
		}
		if k.Total != want {
			t.Errorf("q=%q: %d results, want %d", q, k.Total, want)
		}
	}
	// Names and phones are never searchable.
	var phone, name string
	_ = s.DB.QueryRow(`SELECT requestor_phone FROM tickets WHERE length(requestor_phone) >= 9 LIMIT 1`).Scan(&phone)
	_ = s.DB.QueryRow(`SELECT reported_name FROM tickets WHERE length(reported_name) >= 6 LIMIT 1`).Scan(&name)
	for _, q := range []string{phone, name} {
		if q == "" {
			continue
		}
		var n int
		_ = s.DB.QueryRow(`SELECT COUNT(*) FROM tickets WHERE search_norm LIKE ?`, "%"+models.NormalizeSearch(q)+"%").Scan(&n)
		if n > 0 {
			t.Errorf("personal field is searchable (%d hits)", n)
		}
	}
}
