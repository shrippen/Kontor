package web_test

import (
	"crypto/sha256"
	"encoding/base64"
	"html"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"kontor/internal/services/waiting"
)

var (
	scripts  = regexp.MustCompile(`(?s)<script([^>]*)>(.*?)</script>`)
	handlers = regexp.MustCompile(`<[a-zA-Z][^<>]*\son[a-z]+\s*=`)
	targets  = regexp.MustCompile(`<(?:form|button)\b[^<>]*?\s(?:form)?action="([^"]*)"`)
	loaded   = regexp.MustCompile(`<(?:script|img|link)\b[^<>]*?\s(?:src|href)="([^"]*)"`)
	links    = regexp.MustCompile(`<a\b[^<>]*?\shref="(/[^"#]*)`)
	// foreign is an address with a scheme or a host of its own.
	foreign = regexp.MustCompile(`^(?:[a-zA-Z][a-zA-Z0-9+.-]*:|//)`)
	// barred are elements the policy blocks or leaves empty.
	barred = regexp.MustCompile(`(?i)<(?:style|iframe|object|embed)\b`)
	// calls finds a script that asks another host, e.g. fetch("https://x").
	calls = regexp.MustCompile("(?:\\bfetch\\s*\\(|\\bimport\\b\\s*\\(?|\\bfrom\\b)\\s*[\"'`](?:[a-z]+:)?//")
)

// fetched sends a request without following where it leads.
func fetched(t *testing.T, server *httptest.Server, method, path, cookie string, header http.Header) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(method, server.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	for name, values := range header {
		req.Header[name] = values
	}
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: "kontor_session", Value: cookie})
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res, string(body)
}

// directive returns the sources of one directive of a policy.
func directive(policy, name string) []string {
	for _, part := range strings.Split(policy, ";") {
		fields := strings.Fields(part)
		if len(fields) > 0 && fields[0] == name {
			return fields[1:]
		}
	}
	return nil
}

// Every kind of answer carries the headers that fence the browser in.
func TestHeaders(t *testing.T) {
	server := site(t)
	in := tokens[server]
	cross := http.Header{"Sec-Fetch-Site": {"cross-site"}}
	cover := "/cover/Ann/%5B1994%5D%20Fog%20&%20Sea"
	for _, c := range []struct {
		name, method, path, cookie string
		header                     http.Header
		status                     int
	}{
		{"page", "GET", "/", in, nil, 200},
		{"packed page", "GET", "/bibliothek", in, http.Header{"Accept-Encoding": {"gzip"}}, 200},
		{"sign-in", "GET", "/anmelden", "", nil, 200},
		{"wrong password", "POST", "/anmelden", "", nil, 401},
		{"not signed in", "GET", "/", "", nil, 303},
		{"cleaned path", "GET", "//bibliothek", in, nil, 307},
		{"no page", "GET", "/nichts", in, nil, 404},
		{"no album", "GET", "/album/None", in, nil, 404},
		{"wrong method", "DELETE", "/bibliothek", in, nil, 405},
		{"another site", "POST", "/abmelden", in, cross, 403},
		{"style", "GET", "/static/kontor.css", "", nil, 200},
		{"script", "GET", "/static/keys.js", "", nil, 200},
		{"font", "GET", "/static/kante/fonts/Rajdhani-600.woff2", "", nil, 200},
		{"no file", "GET", "/static/none.js", "", nil, 404},
		{"cover", "GET", cover, in, nil, 200},
		{"health", "GET", "/healthz", "", nil, 200},
		{"state", "GET", "/stand", in, nil, 200},
	} {
		t.Run(c.name, func(t *testing.T) {
			res, _ := fetched(t, server, c.method, c.path, c.cookie, c.header)
			if res.StatusCode != c.status {
				t.Errorf("status %d, not %d", res.StatusCode, c.status)
			}
			for name, want := range map[string]string{
				"X-Frame-Options":        "DENY",
				"X-Content-Type-Options": "nosniff",
				"Referrer-Policy":        "same-origin",
			} {
				if got := res.Header.Get(name); got != want {
					t.Errorf("%s: %q, not %q", name, got, want)
				}
			}
			checkPolicy(t, res.Header.Get("Content-Security-Policy"))
		})
	}
}

func checkPolicy(t *testing.T, policy string) {
	t.Helper()
	for name, want := range map[string]string{
		"default-src":     "'none'",
		"style-src":       "'self'",
		"style-src-attr":  "'unsafe-inline'",
		"img-src":         "'self' data:",
		"font-src":        "'self'",
		"connect-src":     "'self'",
		"form-action":     "'self' https://musicbrainz.org",
		"base-uri":        "'none'",
		"frame-ancestors": "'none'",
	} {
		if got := strings.Join(directive(policy, name), " "); got != want {
			t.Errorf("%s: %q, not %q", name, got, want)
		}
	}
	script := directive(policy, "script-src")
	if len(script) < 2 || script[0] != "'self'" {
		t.Errorf("script-src: %q", script)
		return
	}
	for _, source := range script[1:] {
		if !strings.HasPrefix(source, "'sha256-") {
			t.Errorf("script-src allows %s", source)
		}
	}
}

// covered checks that the policy of a page allows all it holds: its inline
// scripts by their hash, what it loads and where its forms go.
func covered(t *testing.T, policy, path, body string) {
	t.Helper()
	allowed := directive(policy, "script-src")
	for _, script := range scripts.FindAllStringSubmatch(body, -1) {
		if strings.Contains(script[1], "src=") {
			continue
		}
		sum := sha256.Sum256([]byte(script[2]))
		if !slices.Contains(allowed, "'sha256-"+base64.StdEncoding.EncodeToString(sum[:])+"'") {
			t.Errorf("%s: script not covered: %s", path, script[2])
		}
	}
	if found := handlers.FindString(body); found != "" {
		t.Errorf("%s: handler in the page: %s", path, found)
	}
	for _, found := range loaded.FindAllStringSubmatch(body, -1) {
		if !strings.HasPrefix(found[1], "/") || strings.HasPrefix(found[1], "//") {
			t.Errorf("%s: loads %s", path, found[1])
		}
	}
	forms := directive(policy, "form-action")
	for _, found := range targets.FindAllStringSubmatch(body, -1) {
		to, err := url.Parse(html.UnescapeString(found[1]))
		if err != nil || to.Host != "" && !slices.Contains(forms, to.Scheme+"://"+to.Host) {
			t.Errorf("%s: form to %s is not allowed", path, found[1])
		}
	}
}

// Every page that a link leads to from the shelf, and the sign-in.
func TestPolicyCoversPages(t *testing.T) {
	server := site(t)
	res, body := fetched(t, server, "GET", "/anmelden", "", nil)
	covered(t, res.Header.Get("Content-Security-Policy"), "/anmelden", body)

	queue, seen := []string{"/"}, map[string]bool{"/": true}
	for len(queue) > 0 {
		path := queue[0]
		queue = queue[1:]
		res, body := fetched(t, server, "GET", path, tokens[server], nil)
		covered(t, res.Header.Get("Content-Security-Policy"), path, body)
		for _, found := range links.FindAllStringSubmatch(body, -1) {
			next := html.UnescapeString(found[1])
			if !seen[next] {
				seen[next] = true
				queue = append(queue, next)
			}
		}
	}
	if len(seen) < 10 {
		t.Errorf("only %d pages found", len(seen))
	}
}

// The pages the crawl does not reach have nothing the policy blocks either,
// and MusicBrainz' form has its address allowed.
func TestPolicyCoversTemplates(t *testing.T) {
	server := site(t)
	res, _ := fetched(t, server, "GET", "/healthz", "", nil)
	forms := directive(res.Header.Get("Content-Security-Policy"), "form-action")

	names, err := os.ReadDir("templates")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		text, err := os.ReadFile("templates/" + name.Name())
		if err != nil {
			t.Fatal(err)
		}
		if found := handlers.Find(text); found != nil {
			t.Errorf("%s: %s", name.Name(), found)
		}
		local(t, forms, name.Name(), string(text))
		for _, script := range scripts.FindAllSubmatch(text, -1) {
			if name.Name() != "layout.html" && !strings.Contains(string(script[1]), "src=") {
				t.Errorf("%s: inline script", name.Name())
			}
			if strings.Contains(string(script[2]), "{{") {
				t.Errorf("%s: a script that changes has no fixed hash", name.Name())
			}
		}
	}

	to, err := url.Parse(waiting.FormURL)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(forms, to.Scheme+"://"+to.Host) {
		t.Errorf("no form may go to %s", waiting.FormURL)
	}
}

// local checks the text of a template: nothing loaded from elsewhere, forms
// only where the policy lets them go, no element it blocks. An address that
// a template fills in is checked on the pages.
func local(t *testing.T, forms []string, name, text string) {
	t.Helper()
	if found := barred.FindString(text); found != "" {
		t.Errorf("%s: %s is blocked", name, found)
	}
	for _, found := range loaded.FindAllStringSubmatch(text, -1) {
		if foreign.MatchString(found[1]) {
			t.Errorf("%s: loads %s", name, found[1])
		}
	}
	for _, found := range targets.FindAllStringSubmatch(text, -1) {
		if !foreign.MatchString(found[1]) {
			continue
		}
		to, err := url.Parse(found[1])
		if err != nil || !slices.Contains(forms, to.Scheme+"://"+to.Host) {
			t.Errorf("%s: form to %s is not allowed", name, found[1])
		}
	}
}

// The scripts ask only Kontor, as connect-src and script-src let them.
func TestScriptsStayHome(t *testing.T) {
	names, err := filepath.Glob("static/*.js")
	if err != nil || len(names) == 0 {
		t.Fatal(names, err)
	}
	for _, name := range names {
		text, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if found := calls.Find(text); found != nil {
			t.Errorf("%s: %s", name, found)
		}
	}
}
