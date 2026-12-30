package web

import (
	"html/template"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"kontor/internal/i18n"
)

// After an update a browser takes no script of the version before: old and new
// ones do not fit together. So every address names the version.
func TestAssetsNameVersion(t *testing.T) {
	address := regexp.MustCompile(`["'(]/static/[^"')]*`)
	check := func(name, text string) {
		for _, one := range address.FindAllString(text, -1) {
			if !strings.HasSuffix(one, "?v="+build()) {
				t.Errorf("%s: %s names no version", name, one)
			}
		}
	}

	// The text, as a page without data leaves out most of itself.
	files, _ := fs.Glob(templateFiles, "templates/*.html")
	for _, name := range files {
		text, err := fs.ReadFile(versionedFS{templateFiles}, name)
		if err != nil {
			t.Fatal(err)
		}
		check(name, string(text))
	}

	// And that the pages are made of that text.
	rendered := func(name string, page *template.Template, data any) {
		var out strings.Builder
		_ = page.Execute(&out, data) // what comes before the data is enough
		if !strings.Contains(out.String(), "/static/") {
			t.Errorf("%s: no address", name)
		}
		check(name, out.String())
	}
	for name, page := range parse() {
		rendered(name, page, view{Page: name, Lang: i18n.German})
	}
	rendered("fehler", errorPageFrame(), errorView{Lang: i18n.German, Status: http.StatusNotFound})

	// A script that fetches another one names it too.
	scripts, _ := fs.Glob(static, "static/*.js")
	for _, name := range scripts {
		text, _ := fs.ReadFile(static, name)
		for _, one := range regexp.MustCompile("[\"`]/static/[^\"`]+[\"`]").FindAllString(string(text), -1) {
			if !strings.Contains(one, "?v=") {
				t.Errorf("%s: %s names no version", name, one)
			}
		}
	}
}

// What names this version may be kept for good, what names another one never.
func TestAssetsKept(t *testing.T) {
	for query, want := range map[string]string{
		"?v=" + build(): "public, max-age=31536000, immutable",
		"?v=older":      "no-cache",
		"":              "public, max-age=86400", // fonts, named by the style sheets
	} {
		w := httptest.NewRecorder()
		assets().ServeHTTP(w, httptest.NewRequest("GET", "/static/kontor.css"+query, nil))
		if got := w.Header().Get("Cache-Control"); w.Code != http.StatusOK || got != want {
			t.Errorf("%q: %d, %q", query, w.Code, got)
		}
	}
}
