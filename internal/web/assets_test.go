package web

import (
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
	for name, page := range parse() {
		var out strings.Builder
		_ = page.Execute(&out, view{Page: name, Lang: i18n.German}) // what comes before the data is enough
		found := address.FindAllString(out.String(), -1)
		if len(found) == 0 {
			t.Errorf("%s: no address", name)
		}
		for _, one := range found {
			if !strings.HasSuffix(one, "?v="+build()) {
				t.Errorf("%s: %s names no version", name, one)
			}
		}
	}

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
