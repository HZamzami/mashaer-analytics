package handlers

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/a-h/templ"

	"github.com/HZamzami/mashaer-analytics/internal/db"
	"github.com/HZamzami/mashaer-analytics/internal/models"
	"github.com/HZamzami/mashaer-analytics/web/templates"
)

// pushQuery is the canonical page URL query for a filter, including table
// sort and page when they differ from the defaults.
func pushQuery(f models.Filter) string {
	v := f.Values()
	if f.Sort != "opened" || !f.Desc {
		v.Set("sort", f.Sort)
		if f.Desc {
			v.Set("dir", "desc")
		} else {
			v.Set("dir", "asc")
		}
	}
	if f.Page > 1 {
		v.Set("page", strconv.Itoa(f.Page))
	}
	return v.Encode()
}

// DashboardContent returns the KPI row plus out-of-band updates for the
// filter controls, site tabs, chips, header links and ticket table. The
// client then refreshes the map and charts from the filters-applied event.
func (h *Handler) DashboardContent(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	f := filterFrom(w, r)
	vm, err := h.buildVM(ctx, f)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	q := pushQuery(f)
	if q == "" {
		w.Header().Set("HX-Push-Url", "/")
	} else {
		w.Header().Set("HX-Push-Url", "/?"+q)
	}
	ev, _ := json.Marshal(map[string]any{"filters-applied": map[string]string{"query": f.Query(), "site": f.Site}})
	w.Header().Set("HX-Trigger-After-Settle", string(ev))
	h.render(w, r, http.StatusOK, templ.Join(
		templates.DashboardContent(vm),
		templates.HeaderLinks(vm, true),
		templates.SiteTabs(vm, true),
		templates.FilterControls(vm, true),
		templates.Chips(vm, true),
		templates.TicketTable(vm, true),
	))
}

func benchFor(bm map[string]float64) map[string]float64 {
	return map[string]float64{
		"csat":  bm[db.BenchKey("csat", "", "")],
		"ces":   bm[db.BenchKey("ces", "", "")],
		"speed": bm[db.BenchKey("speed", "", "")],
	}
}

// TicketDrawer renders the inspector for one service request.
func (h *Handler) TicketDrawer(w http.ResponseWriter, r *http.Request) {
	f := filterFrom(w, r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		h.render(w, r, http.StatusNotFound, templates.DrawerMessage(f.Lang, templates.T(f.Lang, "drawer.notfound"), templates.T(f.Lang, "drawer.notfound.hint")))
		return
	}
	t, err := h.Store.Ticket(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		h.render(w, r, http.StatusNotFound, templates.DrawerMessage(f.Lang, templates.T(f.Lang, "drawer.notfound"), templates.T(f.Lang, "drawer.notfound.hint")))
		return
	}
	if err != nil {
		h.fail(w, r, err)
		return
	}
	fence, err := h.Store.Fences(r.Context(), f)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.render(w, r, http.StatusOK, templates.TicketDrawer(f.Lang, t, benchFor(h.Store.Benchmarks(r.Context())), f.Query(), fence))
}

// BlockDrawer renders the aggregate inspector for one camp block (المربع).
func (h *Handler) BlockDrawer(w http.ResponseWriter, r *http.Request) {
	f := filterFrom(w, r)
	block := r.PathValue("block")
	site := r.URL.Query().Get("site")
	valid := false
	for _, s := range models.Sites {
		if s == site {
			valid = true
		}
	}
	if !valid {
		site = h.Store.BlockSite(r.Context(), block)
	}
	d, err := h.Store.Block(r.Context(), f, site, block)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.render(w, r, http.StatusOK, templates.BlockDrawer(f.Lang, d, f))
}
