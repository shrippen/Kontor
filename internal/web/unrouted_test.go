package web_test

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// answerTo sends a bare request, signed in unless token is "".
func answerTo(t *testing.T, method, address, token, site string) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest(method, address, strings.NewReader(url.Values{}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept-Language", "de")
	if site != "" {
		req.Header.Set("Sec-Fetch-Site", site)
	}
	if token != "" {
		req.AddCookie(&http.Cookie{Name: "kontor_session", Value: token})
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return res, string(body)
}

// What the mux or the guard against foreign pages refuses gets the page of a
// refusal too; the API, the files and the sound answer as before.
func TestUnrouted(t *testing.T) {
	server := site(t)
	signed := tokens[server]
	const paged, plain, json = "text/html", "text/plain", "application/json"
	for _, c := range []struct {
		method, path, token, site string
		status                    int
		kind, says                string
	}{
		{"GET", "/nichts", signed, "", 404, paged, "Diese Seite oder Datei gibt es nicht."},
		{"DELETE", "/bibliothek", signed, "", 405, paged, "nimmt so eine Anfrage nicht an"},
		{"POST", "/abmelden", signed, "cross-site", 403, paged, "Das ist nicht erlaubt."},
		{"POST", "/anmelden", "", "cross-site", 403, paged, "Das ist nicht erlaubt."},
		{"GET", "/nichts", "", "", 303, "", ""},
		{"GET", "/static/nichts", signed, "", 404, plain, "404 page not found"},
		{"POST", "/static/kontor.css", signed, "", 405, plain, "Method Not Allowed"},
		{"GET", "/ton/nichts", signed, "", 404, plain, "404 page not found"},
		{"GET", "/api/v1/nichts", "", "", 401, json, `"error"`},
		{"POST", "/api/v1/history/1/undo", "", "cross-site", 403, json, `"error"`},
		{"GET", "/bibliothek/", signed, "", 404, paged, "Diese Seite oder Datei gibt es nicht."},
	} {
		res, body := answerTo(t, c.method, server.URL+c.path, c.token, c.site)
		if res.StatusCode != c.status || !strings.HasPrefix(res.Header.Get("Content-Type"), c.kind) || !strings.Contains(body, c.says) {
			t.Errorf("%s %s: %d %q %.80q", c.method, c.path, res.StatusCode, res.Header.Get("Content-Type"), body)
		}
		if c.status == 405 && res.Header.Get("Allow") == "" {
			t.Errorf("%s %s: no Allow", c.method, c.path)
		}
	}

	// The refused sign-out has signed nobody out.
	if status, _ := get(t, server, "/bibliothek", "de"); status != http.StatusOK {
		t.Errorf("signed out: %d", status)
	}
}
