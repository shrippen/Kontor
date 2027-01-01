package web_test

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
)

// fixedLink is an address written out in a template or script, up to where a
// value follows.
var fixedLink = regexp.MustCompile(`(?:(?:href|action|data-url)=|\b(?:fetch|get)\(|\burl: )["'](/[^"'{?#]*)(.?)`)

// Every address a template or script names is one the program knows.
func TestLinksLead(t *testing.T) {
	server := site(t)
	ask := func(method, path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(""))
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		req.AddCookie(&http.Cookie{Name: plainCookie, Value: tokens[server]})
		out := httptest.NewRecorder()
		server.Config.Handler.ServeHTTP(out, req)
		return out
	}
	// A page that only lacks its album says so in other words than this one.
	nowhere := ask(http.MethodGet, "/no-such-page")
	if nowhere.Code != http.StatusNotFound {
		t.Fatalf("an unknown address answers %d", nowhere.Code)
	}
	known := func(method, path string) bool {
		out := ask(method, path)
		return out.Code != http.StatusMethodNotAllowed && (out.Code != http.StatusNotFound || out.Body.String() != nowhere.Body.String())
	}

	seen := 0
	err := fs.WalkDir(os.DirFS("."), ".", func(path string, entry fs.DirEntry, err error) error {
		page := strings.HasPrefix(path, "templates/") || strings.HasPrefix(path, "static/") && strings.HasSuffix(path, ".js")
		if err != nil || entry.IsDir() || !page {
			return err
		}
		text, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, found := range fixedLink.FindAllStringSubmatch(string(text), -1) {
			address, next := found[1], found[2]
			if next == "{" || strings.HasPrefix(address, "/static/") {
				continue // the rest is a value
			}
			seen++
			if !known(http.MethodGet, address) && !known(http.MethodPost, address) {
				t.Errorf("%s names %s, which is no page", path, address)
			}
		}
		return nil
	})
	if err != nil || seen < 50 {
		t.Errorf("%d addresses read: %v", seen, err)
	}
}
