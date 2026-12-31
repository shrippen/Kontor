package web

import (
	"bytes"
	"compress/gzip"
	"html/template"
	"io"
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

// A folder is no asset: its list of files is nobody's business.
func TestAssetsNoList(t *testing.T) {
	for _, path := range []string{"/static/", "/static/kante/"} {
		w := httptest.NewRecorder()
		assets().ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != http.StatusNotFound {
			t.Errorf("%s: %d", path, w.Code)
		}
	}
}

// Who refuses gzip, or names it not, gets the file as it is.
func TestTakesGzip(t *testing.T) {
	for accept, want := range map[string]bool{
		"": false, "br": false, "gzip": true, "br, gzip;q=0.5": true, "gzip;q=0": false, "gzip; q=0.0, br": false,
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("Accept-Encoding", accept)
		if got := takesGzip(r); got != want {
			t.Errorf("%q: %v", accept, got)
		}
	}
}

// Style sheets and scripts go out packed to who can read that, fonts as they are.
func TestAssetsPacked(t *testing.T) {
	for path, packs := range map[string]bool{"kante/shrippen.css": true, "swap.js": true, "kante/fonts/Rajdhani-600.woff2": false} {
		plain, packed := httptest.NewRecorder(), httptest.NewRecorder()
		assets().ServeHTTP(plain, httptest.NewRequest("GET", "/static/"+path, nil))
		ask := httptest.NewRequest("GET", "/static/"+path, nil)
		ask.Header.Set("Accept-Encoding", "gzip, br")
		assets().ServeHTTP(packed, ask)

		got := packed.Body.Bytes()
		if packs {
			if packed.Header().Get("Content-Encoding") != "gzip" || packed.Header().Get("Vary") != "Accept-Encoding" || len(got) > plain.Body.Len()/2 {
				t.Errorf("%s: %v, %d of %d bytes", path, packed.Header(), len(got), plain.Body.Len())
				continue
			}
			unpacked, err := gzip.NewReader(packed.Body)
			if err != nil {
				t.Fatal(err)
			}
			if got, err = io.ReadAll(unpacked); err != nil {
				t.Fatal(err)
			}
		}
		if plain.Header().Get("Content-Encoding") != "" || !bytes.Equal(got, plain.Body.Bytes()) || packed.Header().Get("Content-Type") != plain.Header().Get("Content-Type") {
			t.Errorf("%s: another file or kind when packed: %q", path, packed.Header().Get("Content-Type"))
		}
	}
}
