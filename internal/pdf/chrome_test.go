package pdf

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const page = `<!doctype html><html lang="ar" dir="rtl"><head><meta charset="utf-8"><title>اختبار</title>
<style>@page{size:A4;margin:0} body{margin:0;font-family:sans-serif} .p{width:210mm;height:297mm;overflow:hidden;break-after:page} .p:last-of-type{break-after:auto}</style></head>
<body><div class="p"><h1>تقرير عمليات المشاعر</h1></div><div class="p"><h2>الصفحة الثانية</h2></div>
<script>setTimeout(() => { window.__reportReady = true }, 50)</script></body></html>`

func newServer() *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, page)
	}))
}

func TestRenderAndCache(t *testing.T) {
	if testing.Short() {
		t.Skip("needs Chromium")
	}
	srv := newServer()
	defer srv.Close()
	r := New(slog.New(slog.NewTextHandler(io.Discard, nil)), "", 2)
	defer r.Close()

	t0 := time.Now()
	b, err := r.Render(context.Background(), srv.URL, "k1")
	if errors.Is(err, ErrUnavailable) {
		t.Skip("no Chromium available: ", err)
	}
	if err != nil {
		t.Fatal(err)
	}
	first := time.Since(t0)
	if !bytes.HasPrefix(b, []byte("%PDF-")) {
		t.Fatalf("not a PDF: %q", b[:min(16, len(b))])
	}
	if info := pdfinfo(t, b); info != "" {
		if !strings.Contains(info, "Pages:           2") || !strings.Contains(info, "(A4)") || !strings.Contains(info, "Tagged:          yes") {
			t.Errorf("pdfinfo:\n%s", info)
		}
	}
	t1 := time.Now()
	b2, err := r.Render(context.Background(), srv.URL, "k1")
	if err != nil || !bytes.Equal(b, b2) {
		t.Fatalf("cached render differs: %v", err)
	}
	if time.Since(t1) > first/4 {
		t.Errorf("cache miss? first %v, second %v", first, time.Since(t1))
	}

	// Two renders in parallel both succeed.
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for range 2 {
		wg.Go(func() {
			_, err := r.Render(context.Background(), srv.URL, "")
			errs <- err
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Error(err)
		}
	}
}

// pdfinfo returns Poppler's summary of b, or "" when pdfinfo is absent.
func pdfinfo(t *testing.T, b []byte) string {
	bin, err := exec.LookPath("pdfinfo")
	if err != nil {
		return ""
	}
	f := filepath.Join(t.TempDir(), "x.pdf")
	if err := os.WriteFile(f, b, 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(bin, f).CombinedOutput()
	if err != nil {
		t.Fatalf("pdfinfo: %v %s", err, out)
	}
	return string(out)
}

func TestNeverReadyTimesOut(t *testing.T) {
	if testing.Short() {
		t.Skip("needs Chromium")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `<!doctype html><title>x</title><p>never ready</p>`)
	}))
	defer srv.Close()
	r := New(slog.New(slog.NewTextHandler(io.Discard, nil)), "", 1)
	defer r.Close()
	r.Timeout = 3 * time.Second
	_, err := r.Render(context.Background(), srv.URL, "")
	if errors.Is(err, ErrUnavailable) {
		t.Skip("no Chromium available")
	}
	if err == nil {
		t.Fatal("expected a timeout error")
	}
}

func TestBadBinary(t *testing.T) {
	r := New(slog.New(slog.NewTextHandler(io.Discard, nil)), "/nonexistent/chrome", 1)
	_, err := r.Render(context.Background(), "http://127.0.0.1:1/", "")
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err = %v, want ErrUnavailable", err)
	}
}

func TestLRU(t *testing.T) {
	c := newLRU(2)
	c.put("a", []byte("1"))
	c.put("b", []byte("2"))
	c.get("a")
	c.put("c", []byte("3")) // evicts b (least recent)
	if _, ok := c.get("b"); ok {
		t.Error("b should be evicted")
	}
	if _, ok := c.get("a"); !ok {
		t.Error("a should remain")
	}
}
