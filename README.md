# Kidana Mashaer operational dashboard

GIS dashboard for Kidana service requests across منى / مزدلفة / عرفات: map, KPIs, charts, PDF report and CSV export, built from the operations workbook.

**Stack:** Go 1.27 · net/http · templ · htmx 2 · Alpine 3 · Tailwind v4 (standalone CLI) · MapLibre · ECharts · SQLite (modernc, pure Go) · sqlc · goose · Docker.

## Run it (dev)

```sh
just up        # http://localhost:8080, hot reload; seeds ./data/mashaer.db from "2nd anal .xlsx" on first start
just test      # unit tests
just lint      # golangci-lint, and checks generated code is current
just gen       # after editing .templ files or SQL queries
just reset     # delete the dev database so the next `just up` re-imports the workbook
just           # list every recipe
```

The host needs only Docker and `just`. The workbook is never committed (`*.xlsx` is ignored); point `SEED_XLSX` at another file to use it instead.

## Deploy

The three Kidana apps (mashaer-analytics, Tetra, kidana-qa) share one server.
Each publishes only on localhost; one Caddy, installed on the host
(`sudo dnf install caddy` or `sudo apt install caddy`), serves them on their own
subdomain with automatic HTTPS. Point an `A` record for each subdomain at the
server, then put this in `/etc/caddy/Caddyfile` and run `sudo systemctl reload caddy`:

```caddy
(app) {
	encode zstd gzip
	header {
		Strict-Transport-Security "max-age=31536000; includeSubDomains"
		X-Content-Type-Options nosniff
		X-Frame-Options DENY
		Referrer-Policy strict-origin-when-cross-origin
		-Server
	}
}
mashaer.example.com { import app; reverse_proxy 127.0.0.1:8081 }
tetra.example.com   { import app; reverse_proxy 127.0.0.1:8082 { flush_interval -1 } }
qa.example.com      { import app; reverse_proxy 127.0.0.1:8083 }
```

Replace `example.com` with your domain. Start each app with `just prod` in its repo.

Mashaer: `just prod` (listens on 127.0.0.1:8081, seeds from the workbook on first start). `just backup` writes a consistent SQLite snapshot to `./backups`.
