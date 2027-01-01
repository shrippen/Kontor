package web_test

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Addresses written out, up to where a value follows: in a template those of
// its attributes, in a script every text that begins like one.
var (
	markupLink = regexp.MustCompile(`(?:href|action|data-url|data-live-url|data-scan)=["'](/[^"'{?#]*)(.?)`)
	scriptLink = regexp.MustCompile("[\"'`](/(?:[a-z][^\"'`$?#\\s]*)?)(.?)")
)

// signOutPath ends the session the test asks with, so it is not asked.
const signOutPath = "/abmelden"

// needed is what an address needs to be one: without it the page says it is none.
var needed = map[string]string{"/einstellungen/buchregeln": "?nummer=0"}

// link is an address and how it is asked for.
type link struct {
	address string
	methods []string
}

// methodsOf are those the tag around an attribute uses: a button sends its
// form, which posts; what a script asks for is not known.
func methodsOf(path, before, attribute string) []string {
	if strings.HasSuffix(path, ".js") || strings.HasPrefix(attribute, "data-") {
		return []string{http.MethodGet, http.MethodPost}
	}
	tag := before[strings.LastIndex(before, "<")+1:]
	if strings.HasPrefix(attribute, "action") && (strings.HasSuffix(tag, "form") || strings.Contains(tag, `method="post"`)) {
		return []string{http.MethodPost}
	}
	return []string{http.MethodGet}
}

// addressesIn are the whole addresses a file names: none that a value or
// another text completes ("/album/" + id, place + "/einlagern").
func addressesIn(path, text string) []link {
	links := markupLink
	if strings.HasSuffix(path, ".js") {
		links = scriptLink
	}

	var all []link
	for _, at := range links.FindAllStringSubmatchIndex(text, -1) {
		address, next := text[at[2]:at[3]], text[at[4]:at[5]]
		before := strings.TrimRight(text[:at[0]], " ")
		ending := strings.HasSuffix(before, "+") || strings.HasSuffix(before, "endsWith(")
		open := next == "{" || next == "$" || len(address) > 1 && strings.HasSuffix(address, "/")
		if ending || open || address == signOutPath || strings.HasPrefix(address, "/static/") {
			continue
		}
		all = append(all, link{address, methodsOf(path, text[:at[0]], text[at[0]:at[1]])})
	}
	return all
}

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
		// A link that reads "/kuenstler/<word>" takes the word for an ID and
		// refuses it; a form sent empty may be refused so and still lead.
		if method == http.MethodGet && out.Code == http.StatusBadRequest {
			return false
		}
		return out.Code != http.StatusMethodNotAllowed && (out.Code != http.StatusNotFound || out.Body.String() != nowhere.Body.String())
	}

	if known(http.MethodGet, "/einstellungen/no-such-page") {
		t.Error("an unknown page of the settings is not refused like any other")
	}

	seen := 0
	err := fs.WalkDir(os.DirFS("."), ".", func(path string, entry fs.DirEntry, err error) error {
		page := strings.HasPrefix(path, "templates/") || strings.HasPrefix(path, "static/") && strings.HasSuffix(path, ".js") && !strings.HasPrefix(path, "static/kante/")
		if err != nil || entry.IsDir() || !page {
			return err
		}
		text, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, found := range addressesIn(path, string(text)) {
			seen++
			if !slices.ContainsFunc(found.methods, func(method string) bool { return known(method, found.address+needed[found.address]) }) {
				t.Errorf("%s names %s, which is no page for %v", path, found.address, found.methods)
			}
		}
		return nil
	})
	if err != nil || seen < 50 {
		t.Errorf("%d addresses read: %v", seen, err)
	}
	if known(http.MethodGet, "/no-such-page") {
		t.Error("the session ended on the way: what came after was not checked")
	}
}
