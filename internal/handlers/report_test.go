package handlers_test

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/HZamzami/mashaer-analytics/internal/db"
	"github.com/HZamzami/mashaer-analytics/internal/handlers"
	"github.com/HZamzami/mashaer-analytics/internal/ingest"
	"github.com/HZamzami/mashaer-analytics/internal/pdf"
)

var phoneRe = regexp.MustCompile(`(?:\+?966|\b05)\d{8}\b`)

func TestReportHTML(t *testing.T) {
	res, body := get(t, "/report?lang=ar")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status %d", res.StatusCode)
	}
	for _, want := range []string{`dir="rtl"`, `class="rp-page rp-cover"`, "تقرير عمليات المشاعر", "/static/js/report.js", "/static/css/tokens.css"} {
		if !strings.Contains(body, want) {
			t.Errorf("Arabic report lacks %q", want)
		}
	}
	if n := strings.Count(body, `class="rp-page`); n < 3 {
		t.Errorf("only %d pages", n)
	}
	if phoneRe.MatchString(body) {
		t.Errorf("report contains a phone number: %q", phoneRe.FindString(body))
	}

	res, body = get(t, "/report?lang=en&site=ARAFAT")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status %d", res.StatusCode)
	}
	for _, want := range []string{`dir="ltr"`, "Mashaer Operations Report", "Arafat"} {
		if !strings.Contains(body, want) {
			t.Errorf("English Arafat report lacks %q", want)
		}
	}
}

// The shared test server has no PDF renderer: the download degrades to a
// 503 page that links to the printable HTML report with the same filters.
func TestReportPDFUnavailable(t *testing.T) {
	res, body := get(t, "/report.pdf?lang=en&site=MINA")
	if res.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("status %d, want 503", res.StatusCode)
	}
	if !strings.Contains(body, "/report?") || !strings.Contains(body, "site=MINA") {
		t.Errorf("503 page lacks the fallback link: %s", body)
	}
}

func TestReportPDF(t *testing.T) {
	if testing.Short() {
		t.Skip("needs Chromium")
	}
	dir := t.TempDir()
	store, err := db.Open(filepath.Join(dir, "pdf.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	if _, err := ingest.ImportWorkbook(context.Background(), store.DB, miniWorkbook(), "mini.xlsx"); err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := handlers.New(store, log)
	h.PDF = pdf.New(log, os.Getenv("CHROME_BIN"), 1)
	defer h.PDF.Close()
	mux := http.NewServeMux()
	h.Routes(mux)
	ts := httptest.NewServer(mux)
	defer ts.Close()
	h.SelfURL = ts.URL

	res, err := http.Get(ts.URL + "/report.pdf?lang=ar&site=MINA")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode == http.StatusServiceUnavailable {
		t.Skip("no Chromium available")
	}
	if res.StatusCode != http.StatusOK || !bytes.HasPrefix(b, []byte("%PDF-")) {
		t.Fatalf("status %d, body %q", res.StatusCode, b[:min(64, len(b))])
	}
	cd := res.Header.Get("Content-Disposition")
	if !strings.Contains(cd, `filename="Kidana-Mashaer-Report_1447_Mina_AR_`) || !strings.Contains(cd, "filename*=UTF-8''") {
		t.Errorf("Content-Disposition = %q", cd)
	}
}
