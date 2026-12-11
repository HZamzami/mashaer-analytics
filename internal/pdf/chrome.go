// Package pdf prints server-rendered pages to PDF with headless Chromium.
//
// Chromium is the only practical engine for this report: it shapes Arabic
// correctly, honours RTL layout and CSS paged media, embeds the brand font,
// keeps ECharts SVG as vectors and can rasterise the WebGL maps.
package pdf

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/launcher"
	"github.com/go-rod/rod/lib/proto"
)

// ErrUnavailable means no Chromium could be started.
var ErrUnavailable = errors.New("pdf: headless Chromium is unavailable")

// Renderer owns one shared browser and prints pages to PDF.
type Renderer struct {
	// Bin is an explicit Chrome/Chromium path (CHROME_BIN). Empty means: use
	// a system browser if one is installed, otherwise let go-rod download one.
	Bin string
	// Timeout bounds one render, navigation to finished PDF.
	Timeout time.Duration
	Log     *slog.Logger

	mu      sync.Mutex
	browser *rod.Browser
	lnch    *launcher.Launcher
	sem     chan struct{}
	cache   *lru
}

// New returns a renderer allowing `parallel` concurrent renders.
func New(log *slog.Logger, bin string, parallel int) *Renderer {
	if parallel < 1 {
		parallel = 1
	}
	return &Renderer{Bin: bin, Timeout: 90 * time.Second, Log: log, sem: make(chan struct{}, parallel), cache: newLRU(8)}
}

// connect returns the live browser, launching (or relaunching) it as needed.
func (r *Renderer) connect() (*rod.Browser, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.browser != nil {
		if _, err := r.browser.Version(); err == nil {
			return r.browser, nil
		}
		r.Log.Warn("pdf: browser gone, relaunching")
		r.closeLocked()
	}
	l := launcher.New().Headless(true).
		// WebGL through SwiftShader so MapLibre renders without a GPU.
		Delete("disable-gpu").
		Set("use-gl", "angle").Set("use-angle", "swiftshader-webgl").
		Set("enable-unsafe-swiftshader").Set("ignore-gpu-blocklist").
		Set("font-render-hinting", "none").
		Set("hide-scrollbars")
	switch {
	case r.Bin != "":
		if _, err := os.Stat(r.Bin); err != nil {
			return nil, fmt.Errorf("%w: CHROME_BIN %q: %w", ErrUnavailable, r.Bin, err)
		}
		l = l.Bin(r.Bin)
	default:
		if path, ok := launcher.LookPath(); ok {
			l = l.Bin(path)
		} // else go-rod downloads a pinned Chromium into its cache once
	}
	u, err := l.Launch()
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	b := rod.New().ControlURL(u)
	if err := b.Connect(); err != nil {
		l.Kill()
		return nil, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	r.browser, r.lnch = b, l
	r.Log.Info("pdf: browser ready", "bin", l.Get("rod-bin"))
	return b, nil
}

func (r *Renderer) closeLocked() {
	if r.browser != nil {
		_ = r.browser.Close()
	}
	if r.lnch != nil {
		r.lnch.Kill()
	}
	r.browser, r.lnch = nil, nil
}

// Close shuts the browser down.
func (r *Renderer) Close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.closeLocked()
}

// Render loads url, waits until the page sets window.__reportReady = true and
// prints it to PDF. Results are cached under key (empty key: no caching).
func (r *Renderer) Render(ctx context.Context, url, key string) ([]byte, error) {
	if key != "" {
		if b, ok := r.cache.get(key); ok {
			return b, nil
		}
	}
	select {
	case r.sem <- struct{}{}:
		defer func() { <-r.sem }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	b, err := r.connect()
	if err != nil {
		return nil, err
	}
	out, err := r.print(ctx, b, url)
	if err != nil {
		return nil, err
	}
	if key != "" {
		r.cache.put(key, out)
	}
	return out, nil
}

func (r *Renderer) print(ctx context.Context, b *rod.Browser, url string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, r.Timeout)
	defer cancel()
	page, err := b.Page(proto.TargetCreateTarget{})
	if err != nil {
		return nil, fmt.Errorf("pdf: new page: %w", err)
	}
	defer func() { _ = page.Close() }()
	p := page.Context(ctx)

	// Surface the page's own errors in the server log.
	var consoleMu sync.Mutex
	var problems []string
	go p.EachEvent(func(e *proto.RuntimeConsoleAPICalled) {
		if e.Type != proto.RuntimeConsoleAPICalledTypeError {
			return
		}
		var parts []string
		for _, a := range e.Args {
			if a.Description != "" {
				parts = append(parts, a.Description)
			} else {
				parts = append(parts, a.Value.String())
			}
		}
		consoleMu.Lock()
		problems = append(problems, strings.Join(parts, " "))
		consoleMu.Unlock()
	}, func(e *proto.RuntimeExceptionThrown) {
		consoleMu.Lock()
		problems = append(problems, e.ExceptionDetails.Text+" "+e.ExceptionDetails.Exception.Description)
		consoleMu.Unlock()
	})()

	// A4 at 96 dpi, 2× so the map snapshots stay crisp in print.
	if err := (proto.EmulationSetDeviceMetricsOverride{Width: 794, Height: 1123, DeviceScaleFactor: 2}).Call(p); err != nil {
		return nil, fmt.Errorf("pdf: viewport: %w", err)
	}
	if err := p.Navigate(url); err != nil {
		return nil, fmt.Errorf("pdf: navigate: %w", err)
	}
	if err := p.WaitLoad(); err != nil {
		return nil, fmt.Errorf("pdf: load: %w", err)
	}
	if err := p.Wait(&rod.EvalOptions{JS: `() => window.__reportReady === true`}); err != nil {
		return nil, fmt.Errorf("pdf: report never became ready: %w", err)
	}
	zero := 0.0
	stream, err := p.PDF(&proto.PagePrintToPDF{
		PrintBackground:         true,
		PreferCSSPageSize:       true,
		MarginTop:               &zero,
		MarginBottom:            &zero,
		MarginLeft:              &zero,
		MarginRight:             &zero,
		GenerateTaggedPDF:       true,
		GenerateDocumentOutline: true,
	})
	if err != nil {
		return nil, fmt.Errorf("pdf: print: %w", err)
	}
	out, err := io.ReadAll(stream)
	if err != nil {
		return nil, fmt.Errorf("pdf: read: %w", err)
	}
	consoleMu.Lock()
	for _, m := range problems {
		r.Log.Warn("pdf: page reported a problem", "url", url, "msg", m)
	}
	consoleMu.Unlock()
	return out, nil
}

// lru is a tiny least-recently-used cache of rendered PDFs.
type lru struct {
	mu    sync.Mutex
	cap   int
	order []string
	items map[string][]byte
}

func newLRU(n int) *lru { return &lru{cap: n, items: map[string][]byte{}} }

func (c *lru) get(k string) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	b, ok := c.items[k]
	if ok {
		c.touch(k)
	}
	return b, ok
}

func (c *lru) put(k string, b []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.items[k]; !ok && len(c.order) >= c.cap {
		oldest := c.order[0]
		c.order = c.order[1:]
		delete(c.items, oldest)
	}
	c.items[k] = b
	c.touch(k)
}

func (c *lru) touch(k string) {
	for i, v := range c.order {
		if v == k {
			c.order = append(c.order[:i], c.order[i+1:]...)
			break
		}
	}
	c.order = append(c.order, k)
}
