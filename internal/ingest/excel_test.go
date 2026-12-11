package ingest_test

import (
	"bytes"
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"

	"github.com/HZamzami/mashaer-analytics/internal/db"
	"github.com/HZamzami/mashaer-analytics/internal/ingest"
	"github.com/HZamzami/mashaer-analytics/internal/models"
)

func TestNormalize(t *testing.T) {
	cases := map[string]string{
		"SR\u00a0Closed":    "SR Closed",
		"Kidana Assets ":    "Kidana Assets",
		"External Party ":   "External Party",
		"جهة المعالجة ":     "جهة المعالجة",
		"  مربع\u00a08-6  ": "مربع 8-6",
		"حريق\u00a0في\u00a0المخيم\u00a0\u00a0يوجد": "حريق في المخيم يوجد",
		"\u200fمنى\u200e": "منى",
		"":                "",
		"\u00a0\u00a0":    "",
	}
	for in, want := range cases {
		if got := ingest.Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
	if ingest.HeaderKey("Response\u00a0Esclation ") != "response esclation" {
		t.Error("HeaderKey should lowercase and normalize")
	}
}

func TestParseDuration(t *testing.T) {
	cases := []struct {
		in    string
		want  int64
		valid bool
	}{
		{"0 Days 0 Hours 0 Minutes 18 Seconds", 18, true},
		{"0\u00a0Days\u00a00\u00a0Hours\u00a013\u00a0Minutes\u00a050\u00a0Seconds", 13*60 + 50, true},
		{"0 days 0 hours 19 minutes", 19 * 60, true},
		{"26 days 5 hours 15 minutes", 26*86400 + 5*3600 + 15*60, true},
		{"1 Day 1 Hour 1 Minute 1 Second", 86400 + 3600 + 60 + 1, true},
		{"0 days 0 hours 0 minutes", 0, true},
		{"", 0, false},
		{"NaN", 0, false},
		{"N/A", 0, false},
		{"soon", 0, false},
	}
	for _, c := range cases {
		got := ingest.ParseDuration(c.in)
		if got.Valid != c.valid || (c.valid && got.Int64 != c.want) {
			t.Errorf("ParseDuration(%q) = %+v, want %d valid=%v", c.in, got, c.want, c.valid)
		}
	}
}

func TestExcelSerialAndParseTime(t *testing.T) {
	// 46172.63958333333 is 2026-05-30 15:21 in the workbook.
	got := ingest.ExcelSerialToTime(46172.63958333333)
	if want := time.Date(2026, 5, 30, 15, 21, 0, 0, time.UTC); !got.Equal(want) {
		t.Errorf("ExcelSerialToTime = %v, want %v", got, want)
	}
	for _, in := range []string{"46172.63958333333", "2026-05-30 15:21:00", "5/30/2026 15:21"} {
		tm, ok := ingest.ParseTime(in)
		if !ok || tm.Format(models.TimeLayout) != "2026-05-30 15:21:00" {
			t.Errorf("ParseTime(%q) = %v, %v", in, tm, ok)
		}
	}
	for _, in := range []string{"", "NaN", "garbage", "-5"} {
		if _, ok := ingest.ParseTime(in); ok {
			t.Errorf("ParseTime(%q) should fail", in)
		}
	}
}

func TestPeriodFor(t *testing.T) {
	d := func(m, day, h int) time.Time { return time.Date(2026, time.Month(m), day, h, 0, 0, 0, time.UTC) }
	cases := []struct {
		t    time.Time
		want string
	}{
		{d(3, 5, 19), models.PeriodPreparation},
		{d(5, 1, 23), models.PeriodPreparation},
		{d(5, 2, 0), models.PeriodReadiness},
		{d(5, 22, 23), models.PeriodReadiness},
		{d(5, 23, 0), models.PeriodOperation},
		{d(5, 30, 15), models.PeriodOperation},
	}
	for _, c := range cases {
		if got := ingest.PeriodFor(c.t); got != c.want {
			t.Errorf("PeriodFor(%v) = %s, want %s", c.t, got, c.want)
		}
	}
}

func TestNormalizePhone(t *testing.T) {
	cases := map[string]string{
		"0568502725":       "0568502725",
		"+966 56 850 2725": "0568502725",
		"00966568502725":   "0568502725",
		"568502725":        "0568502725",
		"٠٥٦٨٥٠٢٧٢٥":       "0568502725",
		"":                 "",
	}
	for in, want := range cases {
		if got := ingest.NormalizePhone(in); got != want {
			t.Errorf("NormalizePhone(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestValidMashaerCoord(t *testing.T) {
	if !ingest.ValidMashaerCoord(21.4082903272, 39.8997181757) {
		t.Error("Mina point should be valid")
	}
	for _, c := range [][2]float64{{21.420671, 21.420671}, {21.25792, 39.53032}, {0, 0}} {
		if ingest.ValidMashaerCoord(c[0], c[1]) {
			t.Errorf("%v should be invalid", c)
		}
	}
}

func openMem(t *testing.T) *db.Store {
	t.Helper()
	s, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

// buildWorkbook writes a small synthetic workbook that mirrors the real
// header quirks (NBSP, trailing spaces, Excel serial dates).
func buildWorkbook(t *testing.T) *bytes.Buffer {
	t.Helper()
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	sheet := ingest.SRSheet
	_ = f.SetSheetName("Sheet1", sheet)
	header := []any{"Service Request", "Site", "Source", "Status", "Status Date", "Status Description",
		"Class1", "Class1 English", "Class2", "Class2 English", "LOCATION", "المربع", "المنطقة",
		"REQUESTOR NO.", "Contractor", "زمن الاستجابه", "Response Esclation", "Resolution Time",
		"Resolution Escalation", "Details", "Latitude(Y)", "Longitude(X)", "Internal Priority",
		"تاريخ فتح البلاغ", "تاريخ المباشره", "تاريخ المعالجة", "جهة المعالجة ", "Treat"}
	_ = f.SetSheetRow(sheet, "A1", &header)
	rows := [][]any{
		{64529, "MINA", "Call", "CLOSED", 46172.9055, "SR\u00a0Closed", "حريق", "Fire", "حريق", "Fire", "3/518", "مربع\u00a08-6", "منطقة\u00a0ج",
			"0568502725", "مجموعة\u00a0شركات\u00a0الظاهري", "0\u00a0Days\u00a00\u00a0Hours\u00a00\u00a0Minutes\u00a018\u00a0Seconds", "", "0 days 0 hours 13 minutes", "",
			"حريق\u00a0في\u00a0المخيم", 21.4082903272, 39.8997181757, 1, 46172.63958333333, 46172.64375, 46172.65277777778, "أصول كدانة", "Kidana Assets "},
		{64528, "MINA", "WhatsApp", "CLOSED", 46172.89, "SR Closed", "تسليم", "Tasleem", "مخالفات", "Violations", "19/206", "مربع 34", "منطقة أ",
			"+966 56 091 1119", "", "", "التصعيد الثاني للاستجابة", "", "التصعيد الاول للمعالجه",
			"طفح", 21.41389833, 39.89076548, "", 46160.5, "", 46160.6, "جهات خارجية", "External Party "},
		{57641, "MINA", "Call", "CLOSED", 46100, "SR Closed", "x", "X", "y", "Y", "", "", "",
			"0500000000", "", "N/A", "", "", "", "", 21.420671, 21.420671, 3, 46100.1, "", 46100.2, "", "Kidana Assets"},
		{"not-a-number", "MINA"},
	}
	for i, r := range rows {
		cell, _ := excelize.CoordinatesToCellName(1, i+2)
		row := r
		_ = f.SetSheetRow(sheet, cell, &row)
	}
	// A benchmarks sheet with a non-default value.
	_, _ = f.NewSheet("Sheet12")
	_ = f.SetSheetRow("Sheet12", "A2", &[]any{"CSAT", 0.95})
	buf := &bytes.Buffer{}
	if err := f.Write(buf); err != nil {
		t.Fatal(err)
	}
	return buf
}

func TestImportWorkbookSynthetic(t *testing.T) {
	s := openMem(t)
	ctx := context.Background()
	rep, err := ingest.ImportWorkbook(ctx, s.DB, buildWorkbook(t), "synthetic.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	if rep.Upserted != 3 || rep.Skipped != 1 || rep.BadCoords != 1 {
		t.Fatalf("report = %+v", rep)
	}
	tk, err := s.Ticket(ctx, 64529)
	if err != nil {
		t.Fatal(err)
	}
	if tk.Treat != "Kidana Assets" || tk.BlockName != "مربع 8-6" || tk.StatusDesc != "SR Closed" {
		t.Errorf("sanitization failed: %+v", tk)
	}
	if tk.ResponseSeconds == nil || *tk.ResponseSeconds != 18 || tk.ResolutionSeconds == nil || *tk.ResolutionSeconds != 13*60 {
		t.Errorf("durations: %v %v", tk.ResponseSeconds, tk.ResolutionSeconds)
	}
	if tk.OpenedAt != "2026-05-30 15:21:00" || tk.Period != models.PeriodOperation || tk.Priority != 1 {
		t.Errorf("opened/period/priority: %s %s %d", tk.OpenedAt, tk.Period, tk.Priority)
	}
	if tk.LifespanSeconds == nil || *tk.LifespanSeconds != 1140 { // 15:21 → 15:40
		t.Errorf("lifespan = %v", tk.LifespanSeconds)
	}
	t2, _ := s.Ticket(ctx, 64528)
	if t2.Priority != 3 || t2.ResponseSeconds != nil || t2.DispatchedAt != "" || t2.RequestorPhone != "0560911119" || !t2.Escalated() {
		t.Errorf("defaults/nulls: %+v", t2)
	}
	t3, _ := s.Ticket(ctx, 57641)
	if t3.GeoValid || t3.ResponseSeconds != nil {
		t.Errorf("bad coord / N/A handling: %+v", t3)
	}
	if bm := s.Benchmarks(ctx); bm[db.BenchKey("csat", "", "")] != 0.95 || bm[db.BenchKey("ces", "", "")] != 0.944 {
		t.Errorf("benchmarks = %v", bm)
	}
	// Re-import is idempotent (upsert).
	if _, err := ingest.ImportWorkbook(ctx, s.DB, buildWorkbook(t), "again.xlsx"); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.Count(ctx); n != 3 {
		t.Errorf("count after re-import = %d", n)
	}
}

func TestImportWorkbookRejectsBadFiles(t *testing.T) {
	s := openMem(t)
	if _, err := ingest.ImportWorkbook(context.Background(), s.DB, strings.NewReader("not a zip"), "x.xlsx"); err == nil {
		t.Error("expected error for non-xlsx input")
	}
	f := excelize.NewFile()
	_ = f.SetSheetRow("Sheet1", "A1", &[]any{"foo", "bar"})
	buf := &bytes.Buffer{}
	_ = f.Write(buf)
	if _, err := ingest.ImportWorkbook(context.Background(), s.DB, buf, "x.xlsx"); err == nil {
		t.Error("expected error for workbook without the service request sheet")
	}
}

func TestImportSurveyCSV(t *testing.T) {
	s := openMem(t)
	ctx := context.Background()
	if _, err := ingest.ImportWorkbook(ctx, s.DB, buildWorkbook(t), "synthetic.xlsx"); err != nil {
		t.Fatal(err)
	}
	csv := "\ufeffsr_id,requestor_phone,csat,ces,speed,date\n" +
		"64529,,5,4,3,2026-05-30 18:00:00\n" + // by sr_id
		",966560911119,4,5,5,\n" + // by phone
		"99999,0599999999,2,2,2,\n" + // unmatched
		"64529,,7,,,\n" // invalid score
	rep, err := ingest.ImportSurvey(ctx, s.DB, strings.NewReader(csv), "survey.csv")
	if err != nil {
		t.Fatal(err)
	}
	if rep.MatchedBySRID != 1 || rep.MatchedByPhone != 1 || rep.Unmatched != 1 || rep.Invalid != 1 {
		t.Fatalf("survey report = %+v", rep)
	}
	tk, _ := s.Ticket(ctx, 64529)
	if tk.CSAT == nil || *tk.CSAT != 5 || tk.Speed == nil || *tk.Speed != 3 {
		t.Errorf("scores not attached: %+v %+v", tk.CSAT, tk.Speed)
	}
	k, err := s.KPIs(ctx, models.Filter{})
	if err != nil {
		t.Fatal(err)
	}
	// Two ratings are too few to report: the season benchmark stays on.
	if !k.IsBenchmark || k.SurveyN != 2 || k.CSATPct != 95 {
		t.Errorf("KPIs below the survey threshold: %+v", k)
	}
	// With enough rated tickets the KPIs come from the surveys. SurveyN
	// counts rated tickets, so clone the rated ticket MinSurveyN times.
	for i := 1; i <= models.MinSurveyN; i++ {
		if _, err := s.DB.ExecContext(ctx, `CREATE TEMP TABLE c AS SELECT * FROM tickets WHERE sr_id = 64529;
			UPDATE c SET sr_id = sr_id + ?; INSERT INTO tickets SELECT * FROM c; DROP TABLE c;`, i*1000); err != nil {
			t.Fatal(err)
		}
	}
	k, _ = s.KPIs(ctx, models.Filter{})
	if k.IsBenchmark || k.SurveyN < models.MinSurveyN {
		t.Errorf("KPIs above the survey threshold: %+v", k)
	}
	// Re-importing the workbook must keep survey scores.
	if _, err := ingest.ImportWorkbook(ctx, s.DB, buildWorkbook(t), "again.xlsx"); err != nil {
		t.Fatal(err)
	}
	if tk, _ := s.Ticket(ctx, 64529); tk.CSAT == nil {
		t.Error("workbook re-import wiped survey scores")
	}
	if _, err := ingest.ImportSurvey(ctx, s.DB, strings.NewReader("name,score\nx,1\n"), "bad.csv"); err == nil {
		t.Error("expected error for survey without join column")
	}
}

func repoFile(name string) string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..", name)
}

// TestImportRealWorkbook ingests ./2nd anal .xlsx and checks the profiled
// totals. Skipped when the workbook is absent.
func TestImportRealWorkbook(t *testing.T) {
	path := repoFile("2nd anal .xlsx")
	fh, err := os.Open(path)
	if err != nil {
		t.Skipf("workbook not present: %v", err)
	}
	defer func() { _ = fh.Close() }()
	s := openMem(t)
	ctx := context.Background()
	rep, err := ingest.ImportWorkbook(ctx, s.DB, fh, filepath.Base(path))
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("imported %d rows in %v (skipped %d, bad coords %d)", rep.Upserted, rep.Duration, rep.Skipped, rep.BadCoords)
	if rep.Upserted != 7747 || rep.Skipped != 0 {
		t.Errorf("rows = %d skipped = %d %v", rep.Upserted, rep.Skipped, rep.SkipReasons)
	}
	if rep.BadCoords != 7 {
		t.Errorf("bad coords = %d, want 7", rep.BadCoords)
	}
	wantSites := map[string]int{"MINA": 5891, "ARAFAT": 1360, "MUZDALFA": 496}
	for k, v := range wantSites {
		if rep.Sites[k] != v {
			t.Errorf("site %s = %d, want %d", k, rep.Sites[k], v)
		}
	}
	wantPeriods := map[string]int{models.PeriodPreparation: 1989, models.PeriodReadiness: 3428, models.PeriodOperation: 2330}
	for k, v := range wantPeriods {
		if rep.Periods[k] != v {
			t.Errorf("period %s = %d, want %d", k, rep.Periods[k], v)
		}
	}
	var treatK, treatE, noResp, p1 int
	_ = s.DB.QueryRowContext(ctx, `SELECT SUM(treat='Kidana Assets'), SUM(treat='External Party'),
		SUM(response_seconds IS NULL), SUM(priority=1) FROM tickets`).Scan(&treatK, &treatE, &noResp, &p1)
	if treatK != 6194 || treatE != 1553 {
		t.Errorf("treat split %d / %d", treatK, treatE)
	}
	if noResp != 1753 { // 1,752 empty + 1 "N/A"
		t.Errorf("null responses = %d, want 1753", noResp)
	}
	if p1 != 1340 {
		t.Errorf("P1 = %d, want 1340", p1)
	}
	var bad sql.NullString
	_ = s.DB.QueryRowContext(ctx, `SELECT group_concat(sr_id) FROM tickets WHERE treat LIKE '% ' OR block_name LIKE '%'||char(160)||'%'`).Scan(&bad)
	if bad.Valid {
		t.Errorf("unsanitized values remain in SRs %s", bad.String)
	}
	bm := s.Benchmarks(ctx)
	if bm[db.BenchKey("csat", "", "")] != 0.943 || bm[db.BenchKey("avg_response_min", models.PeriodReadiness, "Kidana")] != 8.64 ||
		bm[db.BenchKey("avg_resolution_min", models.PeriodOperation, "Kidana")] != 42.48 || bm[db.BenchKey("avg_response_min", "All", "Kidana")] != 6.75 {
		t.Errorf("benchmarks parsed wrong: %v", bm)
	}
}
