package web

import (
	"io/fs"
	"strings"
	"testing"
)

// TestCompiledCSS guards the precompiled stylesheet: it must exist and carry
// the kit components plus classes that only appear in templates or JS
// strings. A failure usually means `just css` was not run after an edit.
func TestCompiledCSS(t *testing.T) {
	b, err := fs.ReadFile(Static, "css/app.min.css")
	if err != nil {
		t.Fatalf("app.min.css missing — run `just css`: %v", err)
	}
	css := string(b)
	for _, sel := range []string{
		".btn{", ".card{", ".kpi{", ".drawer{", ".seg{", // kit + dashboard components
		".kpi-dot{", ".bg-fail{", // assembled in JS (legend, chart subtitles)
		"#map{", ".maplibregl-popup-content", "@font-face",
	} {
		if !strings.Contains(css, sel) {
			t.Errorf("app.min.css lacks %q — run `just css`", sel)
		}
	}
	if strings.Contains(css, "@apply") || strings.Contains(css, "@import \"tailwindcss\"") {
		t.Error("app.min.css looks uncompiled")
	}
}

// TestNoCDN keeps the page free of runtime CDN dependencies.
func TestNoCDN(t *testing.T) {
	_ = fs.WalkDir(Static, "js", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, _ := fs.ReadFile(Static, p)
		for _, host := range []string{"unpkg.com", "jsdelivr.net", "cdn.tailwindcss.com"} {
			if strings.Contains(string(b), host) {
				t.Errorf("%s references %s", p, host)
			}
		}
		return nil
	})
}
