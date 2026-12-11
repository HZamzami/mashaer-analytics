package handlers

import (
	"encoding/json"
	"net/http"
)

func writeJSON(w http.ResponseWriter, contentType string, body []byte) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(body) //nolint:gosec // JSON built by the server, sent as application/json
}

// TicketsGeoJSON serves mapped tickets in the filter as GeoJSON points.
func (h *Handler) TicketsGeoJSON(w http.ResponseWriter, r *http.Request) {
	body, err := h.Store.TicketsGeoJSON(r.Context(), filterFrom(w, r))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, "application/geo+json", body)
}

// BlocksGeoJSON serves buffered convex-hull camp-block polygons.
func (h *Handler) BlocksGeoJSON(w http.ResponseWriter, r *http.Request) {
	body, err := h.Store.BlocksGeoJSON(r.Context(), filterFrom(w, r))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, "application/geo+json", body)
}

// Charts serves the ECharts datasets (timeline, Pareto, contractors, phases).
func (h *Handler) Charts(w http.ResponseWriter, r *http.Request) {
	cd, err := h.Store.Charts(r.Context(), filterFrom(w, r))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	body, err := json.Marshal(cd)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, "application/json", body)
}
