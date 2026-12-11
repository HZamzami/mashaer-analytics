// Command server runs the Kidana Mashaer operational GIS dashboard.
package main

import (
	"compress/gzip"
	"context"
	"errors"
	"flag"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/HZamzami/mashaer-analytics/internal/db"
	"github.com/HZamzami/mashaer-analytics/internal/handlers"
	"github.com/HZamzami/mashaer-analytics/internal/ingest"
	"github.com/HZamzami/mashaer-analytics/internal/pdf"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		os.Exit(healthcheck())
	}
	addr := flag.String("addr", envOr("ADDR", ":8080"), "listen address")
	dbPath := flag.String("db", envOr("DB_PATH", "data/mashaer.db"), "SQLite database path")
	seed := flag.String("seed", envOr("SEED_XLSX", "2nd anal .xlsx"), "workbook imported on start when the database is empty")
	reseed := flag.Bool("reseed", false, "re-import the seed workbook even if the database has data")
	selfURL := flag.String("self-url", envOr("SELF_URL", ""), "URL headless Chromium uses to reach this server for PDF reports (default: http://127.0.0.1:<port> from -addr)")
	chromeBin := flag.String("chrome", envOr("CHROME_BIN", ""), "Chrome/Chromium binary for PDF reports (default: system browser, else a downloaded one)")
	flag.Parse()

	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))

	if dir := filepath.Dir(*dbPath); dir != "." {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			log.Error("create data dir", "err", err)
			os.Exit(1)
		}
	}
	store, err := db.Open(*dbPath)
	if err != nil {
		log.Error("open database", "err", err)
		os.Exit(1)
	}
	defer func() { _ = store.Close() }()

	if err := autoSeed(context.Background(), store, *seed, *reseed, log); err != nil {
		log.Warn("seed import failed; the dashboard starts empty — upload a workbook from the UI", "err", err)
	}

	mux := http.NewServeMux()
	h := handlers.New(store, log)
	h.PDF = pdf.New(log, *chromeBin, 2)
	defer h.PDF.Close()
	h.SelfURL = *selfURL
	if h.SelfURL == "" {
		h.SelfURL = selfFromAddr(*addr)
	}
	h.Routes(mux)

	srv := &http.Server{
		Addr:              *addr,
		Handler:           logRequests(log, securityHeaders(gzipMiddleware(mux))),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       5 * time.Minute, // large uploads
		WriteTimeout:      5 * time.Minute,
		IdleTimeout:       2 * time.Minute,
	}

	go func() {
		log.Info("listening", "addr", *addr, "db", *dbPath)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("server", "err", err)
			os.Exit(1)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
	log.Info("stopped")
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

// autoSeed imports the workbook when the tickets table is empty (or when
// forced with -reseed).
func autoSeed(ctx context.Context, store *db.Store, path string, force bool, log *slog.Logger) error {
	n, err := store.Count(ctx)
	if err != nil {
		return err
	}
	if n > 0 && !force {
		log.Info("database ready", "tickets", n)
		return nil
	}
	f, err := os.Open(path) //nolint:gosec // operator-supplied seed path
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	log.Info("importing seed workbook", "file", path)
	rep, err := ingest.ImportWorkbook(ctx, store.DB, f, filepath.Base(path))
	if err != nil {
		return err
	}
	log.Info("seed imported", "rows", rep.Upserted, "skipped", rep.Skipped, "bad_coords", rep.BadCoords,
		"periods", rep.Periods, "took", rep.Duration.Round(time.Millisecond))
	return nil
}

// ---------------------------------------------------------------- middleware

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func logRequests(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sw, r)
		if strings.HasPrefix(r.URL.Path, "/static/") && sw.status < 400 {
			return
		}
		log.Info("http", "method", r.Method, "path", r.URL.Path, "status", sw.status, "took", time.Since(start).Round(time.Microsecond))
	})
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("X-Frame-Options", "SAMEORIGIN")
		next.ServeHTTP(w, r)
	})
}

var gzPool = sync.Pool{New: func() any { w, _ := gzip.NewWriterLevel(io.Discard, gzip.BestSpeed); return w }}

type gzipWriter struct {
	http.ResponseWriter
	gz          *gzip.Writer
	wroteHeader bool
	compress    bool
}

func (g *gzipWriter) WriteHeader(code int) {
	if g.wroteHeader {
		return
	}
	g.wroteHeader = true
	ct := g.Header().Get("Content-Type")
	g.compress = code != http.StatusNoContent && code != http.StatusNotModified && g.Header().Get("Content-Encoding") == "" &&
		(strings.Contains(ct, "html") || strings.Contains(ct, "json") || strings.Contains(ct, "javascript") ||
			strings.Contains(ct, "css") || strings.Contains(ct, "text/plain"))
	if g.compress {
		g.Header().Set("Content-Encoding", "gzip")
		g.Header().Add("Vary", "Accept-Encoding")
		g.Header().Del("Content-Length")
	}
	g.ResponseWriter.WriteHeader(code)
}

func (g *gzipWriter) Write(b []byte) (int, error) {
	if !g.wroteHeader {
		if g.Header().Get("Content-Type") == "" {
			g.Header().Set("Content-Type", http.DetectContentType(b))
		}
		g.WriteHeader(http.StatusOK)
	}
	if g.compress {
		return g.gz.Write(b)
	}
	return g.ResponseWriter.Write(b)
}

func (g *gzipWriter) Unwrap() http.ResponseWriter { return g.ResponseWriter }

func gzipMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") || r.Method == http.MethodHead {
			next.ServeHTTP(w, r)
			return
		}
		gz := gzPool.Get().(*gzip.Writer)
		gz.Reset(w)
		gw := &gzipWriter{ResponseWriter: w, gz: gz}
		defer func() {
			if gw.compress {
				_ = gz.Close()
			}
			gzPool.Put(gz)
		}()
		next.ServeHTTP(gw, r)
	})
}

// selfFromAddr turns a listen address (":8080", "0.0.0.0:80", "[::]:8080")
// into a loopback URL for the PDF renderer.
func selfFromAddr(addr string) string {
	_, port, err := net.SplitHostPort(addr)
	if err != nil || port == "" {
		port = "8080"
	}
	return "http://127.0.0.1:" + port
}

// healthcheck probes /healthz on ADDR so distroless images need no curl.
func healthcheck() int {
	addr := os.Getenv("ADDR")
	if addr == "" {
		addr = ":8080"
	}
	if addr[0] == ':' {
		addr = "127.0.0.1" + addr
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+"/healthz", nil) //nolint:gosec // ADDR is our own listen address
	if err != nil {
		return 1
	}
	resp, err := http.DefaultClient.Do(req) //nolint:gosec // ADDR is our own listen address
	if err != nil {
		return 1
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}
