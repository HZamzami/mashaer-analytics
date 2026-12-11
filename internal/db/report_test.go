package db_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sync"
	"testing"

	"github.com/HZamzami/mashaer-analytics/internal/db"
	"github.com/HZamzami/mashaer-analytics/internal/ingest"
	"github.com/HZamzami/mashaer-analytics/internal/models"
)

var (
	seedOnce  sync.Once
	seedStore *db.Store
	seedErr   error
)

// realStore imports ./2nd anal .xlsx once into a temp database.
func realStore(t *testing.T) *db.Store {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	path := filepath.Join(filepath.Dir(file), "..", "..", "2nd anal .xlsx")
	if _, err := os.Stat(path); err != nil {
		t.Skip("real workbook not present")
	}
	seedOnce.Do(func() {
		s, err := db.Open(filepath.Join(os.TempDir(), "kd-report-test.db"))
		if err != nil {
			seedErr = err
			return
		}
		fh, err := os.Open(path)
		if err != nil {
			seedErr = err
			return
		}
		defer func() { _ = fh.Close() }()
		if _, err := ingest.ImportWorkbook(context.Background(), s.DB, fh, "2nd anal .xlsx"); err != nil {
			seedErr = err
			return
		}
		seedStore = s
	})
	if seedErr != nil {
		t.Fatal(seedErr)
	}
	return seedStore
}

func TestReportReconcilesWithKPIs(t *testing.T) {
	s := realStore(t)
	ctx := context.Background()
	r, err := s.Report(ctx, models.Filter{Lang: "ar"})
	if err != nil {
		t.Fatal(err)
	}
	if r.KPIs.Total != 7747 {
		t.Fatalf("total = %d", r.KPIs.Total)
	}
	// Phases: the profiled split, summing to the total.
	want := map[string]int{"Preparation": 1989, "Readiness": 3428, "Operation": 2330}
	sum := 0
	for _, p := range r.Phases {
		if p.Count != want[p.Period] {
			t.Errorf("phase %s = %d, want %d", p.Period, p.Count, want[p.Period])
		}
		if p.RespMedian == nil || p.RespAvg == nil {
			t.Errorf("phase %s lacks response stats", p.Period)
		}
		sum += p.Count
	}
	if sum != r.KPIs.Total {
		t.Errorf("phases sum %d != total", sum)
	}
	// Sites sum to the total; shares to ~100.
	sum, share := 0, 0.0
	for _, x := range r.Sites {
		sum += x.Count
		share += x.Share
		if x.TopEN == "" {
			t.Errorf("site %s has no top category", x.Site)
		}
	}
	if sum != r.KPIs.Total || share < 99.8 || share > 100.2 {
		t.Errorf("sites sum %d share %.1f", sum, share)
	}
	// Escalation ladder covers every request in both rows.
	for _, row := range [][5]int{r.Ladder.Response, r.Ladder.Resolution} {
		n := 0
		for _, v := range row {
			n += v
		}
		if n != r.KPIs.Total {
			t.Errorf("ladder sums to %d", n)
		}
	}
	// Hottest block matches the block drawer's own count.
	if len(r.Blocks) == 0 {
		t.Fatal("no blocks")
	}
	b := r.Blocks[0]
	bd, err := s.Block(ctx, models.Filter{}, b.Site, b.Block)
	if err != nil || bd.Total != b.Count {
		t.Errorf("block %s: report %d, drawer %d (%v)", b.Block, b.Count, bd.Total, err)
	}
	// Categories are ranked and cumulative.
	for i := 1; i < len(r.Categories); i++ {
		if r.Categories[i].Count > r.Categories[i-1].Count || r.Categories[i].CumPct < r.Categories[i-1].CumPct {
			t.Errorf("categories not ranked at %d", i)
		}
	}
	// Medians and within-target shares, cross-checked independently in Python.
	k := r.KPIs
	if k.MedianResponseMin == nil || *k.MedianResponseMin != 12 || k.MedianResolutionMin == nil || *k.MedianResolutionMin != 28 {
		t.Errorf("medians = %v / %v, want 12 / 28", k.MedianResponseMin, k.MedianResolutionMin)
	}
	if k.ResponseWithinPct == nil || *k.ResponseWithinPct != 42.7 || k.TargetResponseMin != 6.75 {
		t.Errorf("within = %v (target %v), want 42.7%% of 6.75", k.ResponseWithinPct, k.TargetResponseMin)
	}
	for _, c := range r.Charts.Contractor {
		if c.ResponseMin == nil || c.ResponseAvgMin == nil || c.ResponseWithinPct == nil {
			t.Errorf("contractor %s lacks median/avg/within", c.Name)
		}
	}
	if top := r.Charts.Contractor[0]; *top.ResponseMin != 13 || *top.ResponseWithinPct != 41.1 {
		t.Errorf("top contractor median %v within %v, want 13 / 41.1", *top.ResponseMin, *top.ResponseWithinPct)
	}
	if r.Quality.Unmapped != 7 || r.Quality.NoResponse != 1753 {
		t.Errorf("quality = %+v", r.Quality)
	}
	if r.PeakDay.Count == 0 || r.FirstDay == "" || r.LastDay < r.FirstDay {
		t.Errorf("range/peak: %s..%s peak %+v", r.FirstDay, r.LastDay, r.PeakDay)
	}
	if len(r.Hours.Dates) == 0 || r.Hours.Max == 0 {
		t.Error("hour grid empty")
	}
	if len(r.Slowest) != 15 || (r.Slowest[0].ResSec != nil && r.Slowest[1].ResSec != nil && *r.Slowest[0].ResSec < *r.Slowest[1].ResSec) {
		t.Error("slowest list not ordered")
	}
}

func TestReportFiltered(t *testing.T) {
	s := realStore(t)
	f := models.Filter{Site: "MINA", Period: models.PeriodOperation, Lang: "en"}
	r, err := s.Report(context.Background(), f)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Sites) != 1 || r.Sites[0].Site != "MINA" || r.Sites[0].Count != r.KPIs.Total {
		t.Errorf("sites = %+v total %d", r.Sites, r.KPIs.Total)
	}
	if len(r.Phases) != 1 || r.Phases[0].Period != models.PeriodOperation {
		t.Errorf("phases = %+v", r.Phases)
	}
	for _, b := range r.Blocks {
		if b.Site != "MINA" {
			t.Errorf("block from %s in a Mina report", b.Site)
		}
	}
}

// TestReportHasNoPersonalData scans the whole serialised report for phone
// numbers and the personal columns' values.
func TestReportHasNoPersonalData(t *testing.T) {
	s := realStore(t)
	r, err := s.Report(context.Background(), models.Filter{})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(r)
	if regexp.MustCompile(`\b05\d{8}\b|\b9665\d{8}\b`).Match(b) {
		t.Error("report contains a phone number")
	}
	var name string
	_ = s.DB.QueryRow(`SELECT reported_name FROM tickets WHERE length(reported_name) > 6 LIMIT 1`).Scan(&name)
	if name != "" && regexp.MustCompile(regexp.QuoteMeta(name)).Match(b) {
		t.Errorf("report contains a reporter name %q", name)
	}
}
