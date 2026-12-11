# Kidana Mashaer dashboard — build helpers.
# `go run ./cmd/server` needs none of this: app.min.css and the *_templ.go
# files are committed. Run `make generate` after editing templates or CSS.

TAILWIND_VERSION := v4.1.11
TAILWIND_SHA256  := 64805b84af4292e043ea6f86d242f191c0ac75359c1a498455dfe6c642afdbab
TAILWIND         := bin/tailwindcss

.PHONY: generate templ css tools test run

generate: templ css

templ:
	templ generate

css: $(TAILWIND)
	$(TAILWIND) -i web/static/css/build.css -o web/static/css/app.min.css --minify

# Standalone Tailwind CLI (linux-x64), checksum-verified.
tools: $(TAILWIND)
$(TAILWIND):
	mkdir -p bin
	curl -fsSL -o $@.tmp https://github.com/tailwindlabs/tailwindcss/releases/download/$(TAILWIND_VERSION)/tailwindcss-linux-x64
	echo "$(TAILWIND_SHA256)  $@.tmp" | sha256sum -c -
	chmod +x $@.tmp && mv $@.tmp $@

test:
	go vet ./... && go test ./...

run:
	go run ./cmd/server
