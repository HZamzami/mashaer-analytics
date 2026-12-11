package handlers

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/HZamzami/mashaer-analytics/internal/models"
	"github.com/HZamzami/mashaer-analytics/internal/pdf"
	"github.com/HZamzami/mashaer-analytics/web/templates"
)

// makkah is the report clock (UTC+3, no DST); fixed so no tzdata is needed.
var makkah = time.FixedZone("AST", 3*3600)

// reportQuery is the filter as a canonical query string for the report:
// table paging/sorting does not affect it.
func reportQuery(f models.Filter) url.Values {
	q := f.Values()
	q.Del("page")
	q.Del("sort")
	q.Del("dir")
	q.Set("lang", f.Lang)
	return q
}

// withSections adds the canonical ?sec= (only when a subset is chosen) so
// the PDF cache keys and the printed URL agree.
func withSections(q url.Values, raw string) url.Values {
	secs := templates.ParseSections(raw)
	if len(secs) < len(templates.ReportSections) {
		q.Set("sec", strings.Join(secs, ","))
	}
	return q
}

// Report renders the printable A4 report for the current filter. It is also
// the browser-print fallback when headless Chromium is unavailable.
func (h *Handler) Report(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	f := filterFrom(w, r)
	rep, err := h.Store.Report(ctx, f)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	opts, err := h.Store.FilterOptions(ctx, f)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	vm := templates.NewReportVM(rep, opts, h.Store.Meta(ctx), time.Now().In(makkah), templates.ParseSections(r.URL.Query().Get("sec")))
	w.Header().Set("Cache-Control", "no-store")
	h.render(w, r, http.StatusOK, templates.Report(vm))
}

// ReportPDF prints /report with headless Chromium and returns the PDF.
func (h *Handler) ReportPDF(w http.ResponseWriter, r *http.Request) {
	f := filterFrom(w, r)
	q := withSections(reportQuery(f), r.URL.Query().Get("sec"))
	if h.PDF == nil || h.SelfURL == "" {
		h.pdfUnavailable(w, f, q, errors.New("pdf renderer not configured"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	key := q.Encode() + "|" + h.Store.Meta(ctx)["last_import_at"]
	t0 := time.Now()
	b, err := h.PDF.Render(ctx, h.SelfURL+"/report?"+q.Encode(), key)
	if err != nil {
		h.pdfUnavailable(w, f, q, err)
		return
	}
	h.Log.Info("report pdf", "bytes", len(b), "took", time.Since(t0).Round(time.Millisecond), "query", q.Encode())
	name := templates.ReportFileName(f, time.Now().In(makkah))
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`, name, url.PathEscape(name)))
	w.Header().Set("Content-Length", strconv.Itoa(len(b)))
	w.Header().Set("Cache-Control", "private, no-store")
	_, _ = w.Write(b) //nolint:gosec // PDF bytes from Chromium, sent as an attachment
}

// pdfUnavailable answers 503 with a bilingual page that links to the HTML
// report, which prints from any browser.
func (h *Handler) pdfUnavailable(w http.ResponseWriter, f models.Filter, q url.Values, err error) {
	h.Log.Error("report pdf failed", "err", err, "unavailable", errors.Is(err, pdf.ErrUnavailable))
	link := html.EscapeString("/report?" + q.Encode())
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Retry-After", "30")
	w.WriteHeader(http.StatusServiceUnavailable)
	dir := "rtl"
	if f.Lang == "en" {
		dir = "ltr"
	}
	_, _ = fmt.Fprintf(w, `<!doctype html><html dir="%s"><meta charset="utf-8"><title>PDF</title>
<body style="font-family:system-ui,sans-serif;max-width:40rem;margin:4rem auto;padding:0 1rem;line-height:1.6;color:#4C4F53">
<h1 style="font-size:1.25rem">تعذّر إنشاء ملف PDF الآن · The PDF could not be created right now</h1>
<p>افتح نسخة التقرير في المتصفح واطبعها إلى PDF (Ctrl+P). · Open the browser version of the report and print it to PDF (Ctrl+P).</p>
<p><a href="%s" style="color:#8a6d3b;font-weight:600">/report</a></p></body></html>`, dir, link)
}
