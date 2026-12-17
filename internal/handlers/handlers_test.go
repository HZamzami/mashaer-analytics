package handlers_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/xuri/excelize/v2"

	"github.com/HZamzami/mashaer-analytics/internal/db"
	"github.com/HZamzami/mashaer-analytics/internal/handlers"
	"github.com/HZamzami/mashaer-analytics/internal/ingest"
)

var (
	once    sync.Once
	srv     *httptest.Server
	seedErr error
	real    bool
)

func repoFile(name string) string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..", name)
}

// miniWorkbook is used when the real dataset is absent.
func miniWorkbook() *bytes.Buffer {
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	_ = f.SetSheetName("Sheet1", ingest.SRSheet)
	_ = f.SetSheetRow(ingest.SRSheet, "A1", &[]any{"Service Request", "Site", "Source", "Class1", "Class1 English", "Class2", "Class2 English",
		"المربع", "Contractor", "زمن الاستجابه", "Resolution Time", "Latitude(Y)", "Longitude(X)", "Internal Priority",
		"تاريخ فتح البلاغ", "تاريخ المعالجة", "Treat", "REQUESTOR NO."})
	rows := [][]any{
		{64529, "MINA", "Call", "حريق", "Fire", "حريق", "Fire", "مربع 34", "شركة أ", "0 days 0 hours 3 minutes", "0 days 0 hours 20 minutes", 21.4139, 39.8907, 1, 46172.6, 46172.7, "Kidana Assets", "0568502725"},
		{64530, "MINA", "WhatsApp", "مياه", "Water", "تسريب", "Leak", "مربع 34", "شركة أ", "0 days 0 hours 9 minutes", "0 days 1 hours 0 minutes", 21.4141, 39.8909, 3, 46160.5, 46160.6, "External Party", "0500000001"},
		{64531, "ARAFAT", "Call", "كهرباء", "Electrical", "انقطاع", "Outage", "مربع 8-6", "شركة ب", "", "0 days 2 hours 0 minutes", 21.3480, 39.9750, 3, 46150.2, 46150.4, "Kidana Assets", "0500000002"},
	}
	for i, r := range rows {
		cell, _ := excelize.CoordinatesToCellName(1, i+2)
		row := r
		_ = f.SetSheetRow(ingest.SRSheet, cell, &row)
	}
	b := &bytes.Buffer{}
	_ = f.Write(b)
	return b
}

func server(t *testing.T) *httptest.Server {
	t.Helper()
	once.Do(func() {
		dir, err := os.MkdirTemp("", "kd-handlers")
		if err != nil {
			seedErr = err
			return
		}
		store, err := db.Open(filepath.Join(dir, "test.db"))
		if err != nil {
			seedErr = err
			return
		}
		var r io.Reader
		if fh, err := os.Open(repoFile("2nd anal .xlsx")); err == nil {
			defer func() { _ = fh.Close() }()
			r, real = fh, true
		} else {
			r = miniWorkbook()
		}
		if _, err := ingest.ImportWorkbook(context.Background(), store.DB, r, "seed.xlsx"); err != nil {
			seedErr = err
			return
		}
		mux := http.NewServeMux()
		handlers.New(store, slog.New(slog.NewTextHandler(io.Discard, nil))).Routes(mux)
		srv = httptest.NewServer(mux)
	})
	if seedErr != nil {
		t.Fatal(seedErr)
	}
	return srv
}

func get(t *testing.T, path string, hdr ...string) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, server(t).URL+path, nil)
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	b, _ := io.ReadAll(res.Body)
	return res, string(b)
}

func TestEveryRouteReturns200(t *testing.T) {
	block := url.PathEscape("مربع 34")
	cases := []struct {
		path, ctype string
	}{
		{"/", "text/html"},
		{"/?lang=en", "text/html"},
		{"/?site=MINA&period=Operation&priority=1", "text/html"},
		{"/api/tickets.geojson", "application/geo+json"},
		{"/api/tickets.geojson?site=ARAFAT&treat=Kidana+Assets", "application/geo+json"},
		{"/api/blocks.geojson", "application/geo+json"},
		{"/api/blocks.geojson?period=Readiness", "application/geo+json"},
		{"/api/charts", "application/json"},
		{"/api/charts?lang=en&from=2026-05-01&to=2026-05-30", "application/json"},
		{"/partials/dashboard-content", "text/html"},
		{"/partials/dashboard-content?c1=Fire&sort=response&dir=asc&page=1", "text/html"},
		{"/partials/ticket/64529", "text/html"},
		{"/partials/ticket/64529?lang=en", "text/html"},
		{"/partials/block/" + block + "?site=MINA", "text/html"},
		{"/partials/block/" + block, "text/html"},
		{"/static/css/tokens.css", "text/css"},
		{"/static/js/map.js", "javascript"},
		{"/healthz", "text/plain"},
		{"/?q=" + url.QueryEscape("مكيف") + "&out=ignore", "text/html"},
		{"/partials/dashboard-content?out=only&fence=24h&sort=response&dir=desc", "text/html"},
		{"/api/charts?out=ignore", "application/json"},
		{"/api/blocks.geojson?out=only", "application/geo+json"},
		{"/api/tickets.geojson?q=97", "application/geo+json"},
		{"/export.csv", "text/csv"},
		{"/export.csv?lang=en&out=only", "text/csv"},
		{"/report?sec=summary,blocks&out=ignore", "text/html"},
	}
	for _, c := range cases {
		res, body := get(t, c.path)
		if res.StatusCode != http.StatusOK {
			t.Errorf("GET %s = %d: %.200s", c.path, res.StatusCode, body)
			continue
		}
		if ct := res.Header.Get("Content-Type"); !strings.Contains(ct, c.ctype) {
			t.Errorf("GET %s content-type %q, want %q", c.path, ct, c.ctype)
		}
	}
}

func TestDashboardRTLAndLTR(t *testing.T) {
	_, ar := get(t, "/")
	if !strings.Contains(ar, `dir="rtl"`) || !strings.Contains(ar, `lang="ar"`) || !strings.Contains(ar, "لوحة عمليات المشاعر") {
		t.Error("default page should be Arabic RTL")
	}
	_, en := get(t, "/?lang=en")
	if !strings.Contains(en, `dir="ltr"`) || !strings.Contains(en, "Mashaer operations") {
		t.Error("lang=en should render English LTR")
	}
	// The language choice sticks via cookie.
	_, again := get(t, "/", "Cookie", "kd_lang=en")
	if !strings.Contains(again, `dir="ltr"`) {
		t.Error("language cookie ignored")
	}
	for _, want := range []string{`id="map"`, `id="filters"`, `id="chart-timeline"`, `id="chart-pareto"`, `id="drawer"`, "kidana-logo.png", "avenir-next-arabic"} {
		if !strings.Contains(ar, want) {
			t.Errorf("page missing %s", want)
		}
	}
}

func TestDashboardContentPartial(t *testing.T) {
	res, body := get(t, "/partials/dashboard-content?site=MINA&priority=1", "HX-Request", "true")
	if got := res.Header.Get("HX-Push-Url"); got != "/?priority=1&site=MINA" {
		t.Errorf("HX-Push-Url = %q", got)
	}
	if !strings.Contains(res.Header.Get("HX-Trigger-After-Settle"), "filters-applied") {
		t.Error("missing filters-applied trigger")
	}
	for _, id := range []string{`id="dashboard-content"`, `id="filter-controls"`, `id="site-tabs"`, `id="filter-chips"`, `id="ticket-table"`} {
		if !strings.Contains(body, id) {
			t.Errorf("partial missing %s", id)
		}
	}
	if strings.Count(body, `hx-swap-oob="true"`) < 5 {
		t.Error("expected out-of-band swaps for controls, tabs, chips, links and table")
	}
	if strings.Contains(body, "<html") {
		t.Error("partial must not contain the full document")
	}
}

type fc struct {
	Type     string `json:"type"`
	Features []struct {
		ID       int64 `json:"id"`
		Geometry struct {
			Type        string          `json:"type"`
			Coordinates json.RawMessage `json:"coordinates"`
		} `json:"geometry"`
		Properties map[string]any `json:"properties"`
	} `json:"features"`
	Meta map[string]any `json:"meta"`
}

func TestGeoJSON(t *testing.T) {
	_, body := get(t, "/api/tickets.geojson")
	var pts fc
	if err := json.Unmarshal([]byte(body), &pts); err != nil {
		t.Fatal(err)
	}
	if pts.Type != "FeatureCollection" || len(pts.Features) == 0 || pts.Features[0].Geometry.Type != "Point" {
		t.Fatalf("bad tickets geojson: %.200s", body)
	}
	if real && len(pts.Features) != 7740 { // 7,747 − 7 invalid coordinates
		t.Errorf("mapped tickets = %d, want 7740", len(pts.Features))
	}
	for _, k := range []string{"id", "p", "cat", "e", "per"} {
		if _, ok := pts.Features[0].Properties[k]; !ok {
			t.Errorf("point missing property %q", k)
		}
	}

	_, body = get(t, "/api/blocks.geojson")
	var bl fc
	if err := json.Unmarshal([]byte(body), &bl); err != nil {
		t.Fatal(err)
	}
	if len(bl.Features) == 0 || bl.Features[0].Geometry.Type != "Polygon" {
		t.Fatalf("bad blocks geojson: %.200s", body)
	}
	for _, k := range []string{"ticket_count", "p1_count", "avg_response_min", "avg_resolution_min", "escalation_pct", "top_issue_ar", "top_issue_en", "csat_pct"} {
		if _, ok := bl.Features[0].Properties[k]; !ok {
			t.Errorf("block missing property %q", k)
		}
	}
	var ring [][][2]float64
	if err := json.Unmarshal(bl.Features[0].Geometry.Coordinates, &ring); err != nil || len(ring[0]) < 4 || ring[0][0] != ring[0][len(ring[0])-1] {
		t.Errorf("block ring not closed: %v", err)
	}
}

func TestCharts(t *testing.T) {
	_, body := get(t, "/api/charts?lang=en")
	var cd struct {
		Daily      []map[string]any `json:"daily"`
		Pareto     []map[string]any `json:"pareto"`
		Contractor []map[string]any `json:"contractor"`
		Phases     []map[string]any `json:"phases"`
		Targets    map[string]float64
	}
	if err := json.Unmarshal([]byte(body), &cd); err != nil {
		t.Fatal(err)
	}
	if len(cd.Daily) == 0 || len(cd.Pareto) == 0 || len(cd.Contractor) == 0 || len(cd.Phases) != 4 {
		t.Errorf("charts incomplete: daily=%d pareto=%d contractor=%d phases=%d", len(cd.Daily), len(cd.Pareto), len(cd.Contractor), len(cd.Phases))
	}
	if cd.Targets["responseMin"] == 0 {
		t.Error("missing response target")
	}
}

func TestDrawers(t *testing.T) {
	_, body := get(t, "/partials/ticket/64529?lang=en")
	for _, want := range []string{`id="drawer-title"`, "64529", "Lifecycle", "Escalations", "Signpost", "Beneficiary feedback"} {
		if !strings.Contains(body, want) {
			t.Errorf("ticket drawer missing %q", want)
		}
	}
	res, body := get(t, "/partials/ticket/999999999")
	if res.StatusCode != http.StatusNotFound || !strings.Contains(body, "drawer-title") {
		t.Errorf("unknown ticket: status %d", res.StatusCode)
	}
	res, _ = get(t, "/partials/ticket/abc")
	if res.StatusCode != http.StatusNotFound {
		t.Errorf("non-numeric id status %d", res.StatusCode)
	}
	_, body = get(t, "/partials/block/"+url.PathEscape("مربع 34")+"?site=MINA&lang=ar")
	if !strings.Contains(body, "مربع 34") || !strings.Contains(body, "آخر البلاغات") {
		t.Errorf("block drawer: %.300s", body)
	}
}

func upload(t *testing.T, field, name string, content []byte) (*http.Response, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("lang", "en")
	if field != "" {
		fw, _ := mw.CreateFormFile(field, name)
		_, _ = fw.Write(content)
	}
	_ = mw.Close()
	res, err := http.Post(server(t).URL+"/upload?lang=en", mw.FormDataContentType(), &buf)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	b, _ := io.ReadAll(res.Body)
	return res, string(b)
}

func TestUploadSurveyAndErrors(t *testing.T) {
	csv := "sr_id,requestor_phone,csat,ces,speed\n64529,,5,5,4\n,0500000999,3,3,3\n"
	res, body := upload(t, "survey", "survey.csv", []byte(csv))
	if res.StatusCode != http.StatusOK || !strings.Contains(body, "Import finished") {
		t.Fatalf("survey upload: %d %s", res.StatusCode, body)
	}
	if !strings.Contains(res.Header.Get("HX-Trigger"), "dataset-updated") {
		t.Error("upload should trigger dataset-updated")
	}
	// Per-ticket score now shows in the drawer instead of the benchmark.
	_, drawer := get(t, "/partials/ticket/64529?lang=en")
	if !strings.Contains(drawer, "This request&#39;s rating") && !strings.Contains(drawer, "This request's rating") {
		t.Error("drawer should show the uploaded rating")
	}

	res, body = upload(t, "", "", nil)
	if res.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(body, "Choose a workbook") {
		t.Errorf("empty upload: %d %s", res.StatusCode, body)
	}
	res, _ = upload(t, "workbook", "notes.txt", []byte("hello"))
	if res.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("non-xlsx workbook should be rejected, got %d", res.StatusCode)
	}
}

func TestUploadWorkbook(t *testing.T) {
	res, body := upload(t, "workbook", "mini.xlsx", miniWorkbook().Bytes())
	if res.StatusCode != http.StatusOK || !strings.Contains(body, "Requests updated") {
		t.Fatalf("workbook upload: %d %s", res.StatusCode, body)
	}
}
