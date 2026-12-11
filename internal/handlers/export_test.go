package handlers_test

import (
	"encoding/csv"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func TestExportCSV(t *testing.T) {
	res, body := get(t, "/export.csv?lang=en&site=MINA")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status %d", res.StatusCode)
	}
	if !strings.HasPrefix(body, "\uFEFF") {
		t.Error("CSV lacks the UTF-8 BOM Excel needs for Arabic")
	}
	if cd := res.Header.Get("Content-Disposition"); !strings.Contains(cd, "Kidana-Mashaer-Requests_1447_Mina_EN_") || !strings.Contains(cd, ".csv") {
		t.Errorf("filename: %s", cd)
	}
	rows, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(body, "\uFEFF"))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if rows[0][0] != "SR" || rows[0][len(rows[0])-1] != "Extreme resolution" {
		t.Errorf("header = %v", rows[0])
	}
	// Row count equals the dashboard count for the same filter.
	_, page := get(t, "/partials/dashboard-content?site=MINA&lang=en")
	if want := dashboardTotal(t, page); len(rows)-1 != want {
		t.Errorf("CSV has %d rows, dashboard says %d", len(rows)-1, want)
	}
	for _, h := range rows[0] {
		for _, bad := range []string{"phone", "Phone", "name", "Name", "Details", "Reported"} {
			if strings.Contains(h, bad) {
				t.Errorf("personal column %q exported", h)
			}
		}
	}
	if phoneRe.MatchString(body) {
		t.Errorf("CSV contains a phone number: %q", phoneRe.FindString(body))
	}

	// Search and "only extremes" apply.
	_, all := get(t, "/export.csv?lang=en")
	_, only := get(t, "/export.csv?lang=en&out=only")
	_, q := get(t, "/export.csv?lang=en&q="+url.QueryEscape("مكيف"))
	if !(strings.Count(only, "\n") < strings.Count(all, "\n") && strings.Count(q, "\n") < strings.Count(all, "\n")) {
		t.Error("filters were not applied to the CSV")
	}
	if real && !strings.Contains(only, ",yes") {
		t.Error("extreme flags missing under out=only")
	}
}

func TestReportSectionsAndExtremes(t *testing.T) {
	_, body := get(t, "/report?lang=en&sec=blocks,summary&out=ignore")
	if n := strings.Count(body, `class="rp-page`); n != 3 {
		t.Errorf("cover + 2 sections expected, got %d pages", n)
	}
	// Numbering follows the canonical order: summary 01, blocks 02.
	si, bi := strings.Index(body, ">01<"), strings.Index(body, ">02<")
	if si < 0 || bi < 0 || si > bi {
		t.Errorf("section numbers not sequential (01 at %d, 02 at %d)", si, bi)
	}
	if !strings.Contains(body, "Extreme times") {
		t.Error("scope lacks the extreme-times chip")
	}
	_, body = get(t, "/report?lang=en&sec=method&out=ignore")
	if !strings.Contains(body, "were ignored") {
		t.Error("method page does not explain the ignored extreme times")
	}
	_, body = get(t, "/report?lang=en&sec=bogus")
	if n := strings.Count(body, `class="rp-page`); n < 10 {
		t.Errorf("unknown sections should fall back to the full report, got %d pages", n)
	}
}

var totalRe = regexp.MustCompile(`<span class="num font-semibold text-ink">([\d,]+)</span>`)

// dashboardTotal reads the request count shown in the filter-chips row.
func dashboardTotal(t *testing.T, html string) int {
	t.Helper()
	m := totalRe.FindStringSubmatch(html)
	if m == nil {
		t.Fatal("no total in dashboard partial")
	}
	n, _ := strconv.Atoi(strings.ReplaceAll(m[1], ",", ""))
	return n
}
