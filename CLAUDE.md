# Kidana Mashaer Operational GIS Dashboard

## Tech Stack (Strict)
- **Language:** Go 1.23+
- **HTTP Server:** Standard library `net/http` ONLY (`http.NewServeMux()` using Go 1.22+ patterns like `"GET /partials/ticket/{id}"` and `r.PathValue("id")`). Do NOT install `chi`, `gin`, `echo`, or `fiber`.
- **Templates:** `github.com/a-h/templ` (`*_templ.go` generated via `templ generate`). Render directly in handlers using `component.Render(r.Context(), w)`.
- **Excel Parser:** `github.com/xuri/excelize/v2`
- **Database:** SQLite via `modernc.org/sqlite` (pure Go, CGO-free) with `PRAGMA journal_mode=WAL; PRAGMA synchronous=NORMAL; PRAGMA foreign_keys=ON;`.
- **Frontend:** HTMX 2.x + Alpine.js 3.x + Tailwind CSS (CDN or standalone CLI) + **MapLibre GL JS 4.x** (OpenStreetMap / Carto vector-raster styles) + **Apache ECharts 5.x**.

## Project Layout
```text
cmd/
  server/main.go         # HTTP server startup, auto-seed check, route registration
internal/
  db/
    schema.sql           # SQLite DDL + indexes
    queries.go           # Parameterized SQL queries & aggregations
  ingest/
    excel.go             # Excel parser, \u00a0 sanitizer, duration parser, upsert logic
    excel_test.go        # Unit tests for parser & edge cases
  handlers/
    dashboard.go         # Full page renders
    partials.go          # HTMX HTML fragment handlers (/partials/*)
    api.go               # GeoJSON & ECharts JSON endpoints (/api/*)
    upload.go            # Multipart .xlsx upload handler
  models/
    models.go            # Domain structs & filter criteria
web/
  templates/             # .templ files (layout, map, filters, kpis, drawer, table)
  static/                # Custom JS (maplibre controller, echarts init) & CSS