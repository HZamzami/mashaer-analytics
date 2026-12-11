# Kidana Mashaer dashboard. Run `just` to list recipes.
# PORT (default 8080) and SEED_XLSX (default "./2nd anal .xlsx") are read
# from the environment by compose.yaml.

port := env("PORT", "8080")

default:
    @just --list

# Build the image and start the dashboard in the background
up:
    docker compose up --build -d
    @echo "Dashboard: http://localhost:{{port}}  (logs: just logs)"

# Stop the dashboard (the database volume is kept)
down:
    docker compose down

# Follow the server logs
logs:
    docker compose logs -f

# Wipe the database volume; the next `just up` re-imports the seed workbook
reset:
    docker compose down -v

# Run locally without Docker
dev:
    go run ./cmd/server

# Regenerate templ files and app.min.css
generate:
    make generate

# go vet + tests
test:
    make test
