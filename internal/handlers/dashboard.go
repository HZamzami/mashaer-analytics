// Package handlers wires the dashboard's HTTP endpoints (stdlib net/http
// with Go 1.22+ pattern routing).
package handlers

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/a-h/templ"

	"github.com/HZamzami/mashaer-analytics/internal/db"
	"github.com/HZamzami/mashaer-analytics/internal/models"
	"github.com/HZamzami/mashaer-analytics/internal/pdf"
	"github.com/HZamzami/mashaer-analytics/web"
	"github.com/HZamzami/mashaer-analytics/web/templates"
)

// PageSize is the ticket table page length.
const PageSize = 50

// MaxUploadBytes caps POST /upload bodies.
const MaxUploadBytes = 64 << 20

// Handler holds dependencies for every route.
type Handler struct {
	Store *db.Store
	Log   *slog.Logger
	// PDF prints the report; SelfURL is how Chromium reaches this server
	// (e.g. http://127.0.0.1:8080). Either unset: /report.pdf answers 503.
	PDF     *pdf.Renderer
	SelfURL string
}

// New builds a Handler.
func New(store *db.Store, log *slog.Logger) *Handler {
	if log == nil {
		log = slog.Default()
	}
	return &Handler{Store: store, Log: log}
}

// Routes registers every endpoint on mux.
func (h *Handler) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /{$}", h.Dashboard)
	mux.HandleFunc("GET /api/tickets.geojson", h.TicketsGeoJSON)
	mux.HandleFunc("GET /api/blocks.geojson", h.BlocksGeoJSON)
	mux.HandleFunc("GET /api/charts", h.Charts)
	mux.HandleFunc("GET /partials/dashboard-content", h.DashboardContent)
	mux.HandleFunc("GET /partials/ticket/{id}", h.TicketDrawer)
	mux.HandleFunc("GET /partials/block/{block}", h.BlockDrawer)
	mux.HandleFunc("POST /upload", h.Upload)
	mux.HandleFunc("GET /report", h.Report)
	mux.HandleFunc("GET /report.pdf", h.ReportPDF)
	mux.HandleFunc("GET /export.csv", h.ExportCSV)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("GET /favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/static/img/favicon.png", http.StatusMovedPermanently)
	})
	static := http.StripPrefix("/static/", http.FileServerFS(web.Static))
	mux.Handle("GET /static/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Embedded files carry no modification time, so a long max-age would
		// keep serving the old JS/CSS for an hour after a rebuild. Revalidate.
		w.Header().Set("Cache-Control", "no-cache")
		static.ServeHTTP(w, r)
	}))
}

const langCookie = "kd_lang"

// filterFrom parses the filter, falling back to the language cookie, and
// remembers an explicit language choice.
func filterFrom(w http.ResponseWriter, r *http.Request) models.Filter {
	q := r.URL.Query()
	if lang := q.Get("lang"); lang == "ar" || lang == "en" {
		http.SetCookie(w, &http.Cookie{Name: langCookie, Value: lang, Path: "/", MaxAge: 365 * 24 * 3600, HttpOnly: true, SameSite: http.SameSiteLaxMode}) //nolint:gosec // UI language, not a secret; Caddy serves HTTPS
	} else if c, err := r.Cookie(langCookie); err == nil && (c.Value == "ar" || c.Value == "en") {
		q.Set("lang", c.Value)
	}
	return models.ParseFilter(q)
}

func (h *Handler) buildVM(ctx context.Context, f models.Filter) (templates.PageVM, error) {
	vm := templates.PageVM{F: f}
	var err error
	if vm.K, err = h.Store.KPIs(ctx, f); err != nil {
		return vm, err
	}
	if vm.Opts, err = h.Store.FilterOptions(ctx, f); err != nil {
		return vm, err
	}
	if vm.Table, err = h.Store.Tickets(ctx, f, PageSize); err != nil {
		return vm, err
	}
	if vm.SiteCounts, err = h.Store.SiteCounts(ctx, f); err != nil {
		return vm, err
	}
	if vm.Cats, err = h.Store.CategorySlots(ctx); err != nil {
		return vm, err
	}
	if vm.AutoFence, err = h.Store.Fences(ctx, models.Filter{}); err != nil {
		return vm, err
	}
	vm.Meta = h.Store.Meta(ctx)
	n, err := h.Store.Count(ctx)
	if err != nil {
		return vm, err
	}
	vm.Empty = n == 0
	return vm, nil
}

func (h *Handler) fail(w http.ResponseWriter, r *http.Request, err error) {
	h.Log.Error("request failed", "method", r.Method, "path", r.URL.Path, "err", err)
	http.Error(w, "The server could not load this view. Check the server log for details.", http.StatusInternalServerError)
}

func (h *Handler) render(w http.ResponseWriter, r *http.Request, status int, c templ.Component) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := c.Render(r.Context(), w); err != nil {
		h.Log.Error("render failed", "path", r.URL.Path, "err", err)
	}
}

// Dashboard renders the full page.
func (h *Handler) Dashboard(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	f := filterFrom(w, r)
	vm, err := h.buildVM(ctx, f)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Vary", "HX-Request, Cookie")
	h.render(w, r, http.StatusOK, templates.Page(vm))
}
