package web_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// call asks the API; secret "" shows no token.
func call(t *testing.T, server *httptest.Server, method, path, secret, body string) (*http.Response, map[string]any) {
	t.Helper()
	req, err := http.NewRequest(method, server.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if secret != "" {
		req.Header.Set("Authorization", "Bearer "+secret)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if res.Header.Get("Content-Type") == "application/json" {
		if err := json.Unmarshal(data, &out); err != nil {
			t.Fatalf("%s: %v: %s", path, err, data)
		}
	}
	return res, out
}

func tokenOf(t *testing.T, server *httptest.Server) string {
	t.Helper()
	secret, err := signIns[server].NewToken("test", model.TokenReads, "")
	if err != nil {
		t.Fatal(err)
	}
	return secret
}

func TestAPIAlbums(t *testing.T) {
	server := site(t)
	secret := tokenOf(t, server)

	res, got := call(t, server, http.MethodGet, "/api/v1/albums?per_page=1&page=2", secret, "")
	items, _ := got["items"].([]any)
	if res.StatusCode != http.StatusOK || len(items) != 1 || got["total"] != 2.0 || got["more"] != false || got["per_page"] != 1.0 {
		t.Fatalf("%d %v", res.StatusCode, got)
	}
	if _, got = call(t, server, http.MethodGet, "/api/v1/albums?page=9", secret, ""); got["items"] == nil || len(got["items"].([]any)) != 0 {
		t.Errorf("past the end: %v", got)
	}
	if _, got = call(t, server, http.MethodGet, "/api/v1/albums?q=quiet", secret, ""); got["total"] != 1.0 {
		t.Errorf("search: %v", got)
	}

	res, got = call(t, server, http.MethodGet, "/api/v1/albums/Ann/%5B1994%5D%20Fog%20&%20Sea", secret, "")
	tracks, _ := got["tracks"].([]any)
	if res.StatusCode != http.StatusOK || got["title"] != "Fog & Sea" || len(tracks) != 1 {
		t.Errorf("%d %v", res.StatusCode, got)
	}
}

func TestAPIReads(t *testing.T) {
	server := site(t)
	secret := tokenOf(t, server)
	for _, path := range []string{"/api/v1/inbox", "/api/v1/history", "/api/v1/news"} {
		res, got := call(t, server, http.MethodGet, path, secret, "")
		if res.StatusCode != http.StatusOK || got["items"] == nil || got["page"] != 1.0 {
			t.Errorf("%s: %d %v", path, res.StatusCode, got)
		}
	}
	res, got := call(t, server, http.MethodGet, "/api/v1/jobs", secret, "")
	if res.StatusCode != http.StatusOK || got["jobs"] == nil || got["scans"] == nil || got["downloads"] == nil {
		t.Errorf("jobs: %d %v", res.StatusCode, got)
	}
	res, _ = call(t, server, http.MethodGet, "/api/v1/openapi.yaml", secret, "")
	if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "application/yaml" {
		t.Errorf("description: %d %v", res.StatusCode, res.Header)
	}
}

// Errors are JSON, with the right status.
func TestAPIErrors(t *testing.T) {
	server := site(t)
	secret := tokenOf(t, server)
	for _, c := range []struct {
		method, path, body string
		want               int
	}{
		{"GET", "/api/v1/albums/No/Such", "", 404},
		{"GET", "/api/v1/nothing", "", 404},
		{"GET", "/api/v2/albums", "", 404},
		{"DELETE", "/api/v1/albums", "", 405},
		{"GET", "/api/v1/scan", "", 405},
		{"GET", "/api/v1/albums?page=0", "", 400},
		{"GET", "/api/v1/albums?per_page=201", "", 400},
		{"GET", "/api/v1/history?page=x", "", 400},
		{"POST", "/api/v1/inbox/search", "", 400},
		{"POST", "/api/v1/inbox/search", `{"folders": []}`, 400},
		{"POST", "/api/v1/inbox/search", `{"folder": "a"}`, 400},
		// Nothing serves the queue, as while read_only.
		{"POST", "/api/v1/inbox/search", `{"folders": ["auto/Fog"]}`, 409},
		{"POST", "/api/v1/scan", "", 202},
	} {
		res, got := call(t, server, c.method, c.path, secret, c.body)
		if res.StatusCode != c.want || c.want >= 400 && got["error"] == nil {
			t.Errorf("%s %s: %d %v, want %d", c.method, c.path, res.StatusCode, got, c.want)
		}
	}
}

// Without a token that holds there is nothing, and a sign-in of the pages
// counts for nothing.
func TestAPIToken(t *testing.T) {
	server := site(t)
	secret := tokenOf(t, server)
	signIn := signIns[server]

	// Each address without a token; a wrong one only once, as five are braked.
	every := []string{"/api/v1/albums", "/api/v1/openapi.yaml", "/api/v1/nothing"}
	refused := func(what, secret string, paths ...string) {
		t.Helper()
		for _, path := range paths {
			res, got := call(t, server, http.MethodGet, path, secret, "")
			if res.StatusCode != http.StatusUnauthorized || got["error"] == nil || res.Header.Get("WWW-Authenticate") != "Bearer" {
				t.Errorf("%s %s: %d %v", what, path, res.StatusCode, got)
			}
		}
	}
	refused("none", "", every...)
	refused("made up", "kontor_"+strings.Repeat("0", 64), every[0])
	refused("the session's", tokens[server], every[1])

	// The cookie of the pages.
	req, _ := http.NewRequest(http.MethodGet, server.URL+"/api/v1/albums", nil)
	req.AddCookie(&http.Cookie{Name: "kontor_session", Value: tokens[server]})
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Errorf("cookie: %d", res.StatusCode)
	}

	list, err := signIn.Tokens()
	if err != nil || len(list) != 1 {
		t.Fatal(list, err)
	}
	if err := signIn.RevokeToken(list[0].ID); err != nil {
		t.Fatal(err)
	}
	refused("revoked", secret, every...)

	// The database holds no secret, only its hash.
	var kept string
	if err := databases[server].QueryRow("SELECT group_concat(name || hash) FROM api_tokens").Scan(&kept); err == nil && strings.Contains(kept, secret) {
		t.Error("the secret is kept")
	}
}

var shownSecret = regexp.MustCompile(`kontor_[0-9a-f]{64}`)

// A token is made and revoked on its page, and shown once.
func TestTokenPage(t *testing.T) {
	server := site(t)
	form := func(path string, values url.Values, site string) (int, string) {
		req, _ := http.NewRequest(http.MethodPost, server.URL+path, strings.NewReader(values.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Sec-Fetch-Site", site)
		req.AddCookie(&http.Cookie{Name: "kontor_session", Value: tokens[server]})
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(body)
	}

	if code, _ := form("/wartung/zugang", url.Values{"name": {"x"}}, "cross-site"); code != http.StatusForbidden {
		t.Errorf("from another site: %d", code)
	}
	if code, _ := form("/wartung/zugang", url.Values{"name": {"  "}}, "same-origin"); code != http.StatusBadRequest {
		t.Errorf("no name: %d", code)
	}
	code, body := form("/wartung/zugang", url.Values{"name": {"Backup script"}}, "same-origin")
	secret := shownSecret.FindString(body)
	if code != http.StatusOK || secret == "" || !strings.Contains(body, "Backup script") {
		t.Fatalf("%d:\n%s", code, body)
	}
	if res, _ := call(t, server, http.MethodGet, "/api/v1/albums", secret, ""); res.StatusCode != http.StatusOK {
		t.Errorf("the new token: %d", res.StatusCode)
	}
	if _, body = get(t, server, "/wartung/zugang", "de"); shownSecret.MatchString(body) || !strings.Contains(body, "Backup script") {
		t.Errorf("shown again:\n%s", body)
	}

	// A screen reader hears which token a button revokes.
	if !strings.Contains(body, `<span class="sr-only"> Backup script</span></button>`) {
		t.Errorf("the button names no token:\n%s", body)
	}

	list, err := signIns[server].Tokens()
	if err != nil || len(list) != 1 {
		t.Fatal(list, err)
	}
	if code, _ = form("/wartung/zugang/widerrufen", url.Values{"id": {"1"}}, "same-origin"); code != http.StatusOK {
		t.Errorf("revoke: %d", code)
	}
	if res, _ := call(t, server, http.MethodGet, "/api/v1/albums", secret, ""); res.StatusCode != http.StatusUnauthorized {
		t.Errorf("revoked: %d", res.StatusCode)
	}
	if code, _ = form("/wartung/zugang/widerrufen", url.Values{"id": {"1"}}, "same-origin"); code != http.StatusNotFound {
		t.Errorf("revoke again: %d", code)
	}
}

// With the queue served, a search is taken as the button of the inbox takes
// it; a folder Kontor does not list is skipped.
func TestAPISearch(t *testing.T) {
	d := testkit.Database(t)
	folders := testkit.Folders(t)
	server, in := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)
	served(t, in)

	res, got := call(t, server, http.MethodPost, "/api/v1/inbox/search", tokenOf(t, server), `{"folders": ["auto/Nothing"]}`)
	if res.StatusCode != http.StatusAccepted || got["taken"] != 0.0 || got["skipped"] != 1.0 {
		t.Errorf("%d %v", res.StatusCode, got)
	}
}

// Wrong tokens are braked; the right one from the same address still works.
func TestAPIBrake(t *testing.T) {
	server := site(t)
	secret := tokenOf(t, server)
	for i := range 5 {
		if res, _ := call(t, server, http.MethodGet, "/api/v1/albums", "kontor_wrong", ""); res.StatusCode != http.StatusUnauthorized {
			t.Fatalf("wrong token %d: %d", i, res.StatusCode)
		}
	}
	if res, got := call(t, server, http.MethodGet, "/api/v1/albums", "kontor_wrong", ""); res.StatusCode != http.StatusTooManyRequests || got["error"] == nil {
		t.Errorf("sixth wrong token: %d %v", res.StatusCode, got)
	}
	if res, _ := call(t, server, http.MethodGet, "/api/v1/albums", secret, ""); res.StatusCode != http.StatusOK {
		t.Errorf("right token: %d", res.StatusCode)
	}
}

// The album list of a full collection answers within the budget (A-05).
func TestSpeedAPI(t *testing.T) {
	skipRaced(t)

	d := testkit.Database(t)
	albums := repos.NewAlbums(d)
	entries := make([]model.Entry, 0, speedAlbums)
	for i := range speedAlbums {
		entries = append(entries, model.Entry{
			Album: model.Album{Folder: fmt.Sprintf("Artist %d/[%d] Album %d", i%900, 1960+i%66, i), Artist: fmt.Sprintf("Artist %d", i%900),
				Title: fmt.Sprintf("Album %d", i), Year: 1960 + i%66, Codec: "flac", Tracks: 8 + i%20},
			Cover: &model.Cover{Color: "#336699", Thumb: []byte{1}},
		})
	}
	if err := albums.Put(entries); err != nil {
		t.Fatal(err)
	}

	folders := testkit.Folders(t)
	server, _ := serveInbox(t, d, library.New(albums, repos.NewMark(d), folders, rules(t)), folders, nil)
	secret := tokenOf(t, server)
	for _, path := range []string{"/api/v1/albums", "/api/v1/albums?per_page=200&page=35", "/api/v1/albums?q=album%2012"} {
		ask := func() {
			if res, _ := call(t, server, http.MethodGet, path, secret, ""); res.StatusCode != http.StatusOK {
				t.Errorf("%s: %d", path, res.StatusCode)
			}
		}
		ask() // warm up
		within(t, path, pageBudget, ask)
	}
}
