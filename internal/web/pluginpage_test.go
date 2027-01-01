package web_test

import (
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"kontor/internal/repos"
	"kontor/internal/services/fetch"
	"kontor/internal/services/supply"
)

const supplyKey = "q8Zt3vXbN1mKc7RyLw5Hs0UeJf2GdPaT+oi="

// supplyFor wires what gets the plugins of a test.
func supplyFor(t *testing.T, d *sql.DB, plugins *fetch.Service) *supply.Service {
	t.Helper()
	return supply.New(supply.Parts{Store: repos.NewSecrets(d), Secret: supplyKey, Dir: t.TempDir(), Plugins: plugins, Arch: "amd64"})
}

// newForge is a Gitea with one package, of a plugin that is not there.
func newForge(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/login/oauth/access_token":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"access_token":"good","refresh_token":"r","expires_in":3600}`)
		case r.Header.Get("Authorization") != "Bearer good":
			w.WriteHeader(http.StatusUnauthorized)
		default:
			fmt.Fprint(w, `[{"tag_name":"v2","published_at":"2027-01-01T00:00:00Z","assets":[
				{"name":"other_2.0_linux_amd64.tar.gz"},{"name":"other_2.0_linux_amd64.tar.gz.sha256"}]}]`)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func sourceForm(forge *httptest.Server, pairs ...string) url.Values {
	out := url.Values{"art": {"gitea"}, "adresse": {forge.URL + "/me/plugins"}, "anmeldung": {"token"}, "token": {"good"}, "passwort": {password}}
	for i := 0; i+1 < len(pairs); i += 2 {
		out.Set(pairs[i], pairs[i+1])
	}
	return out
}

// A repository is named with the password only; then the page offers what is
// there. No secret is ever shown.
func TestPluginSource(t *testing.T) {
	server, forge := supplied(t), newForge(t)
	token := tokens[server]
	const save = "/einstellungen/plugins/quelle"
	for name, c := range map[string]struct {
		form url.Values
		code int
		want string
	}{
		"wrong password": {sourceForm(forge, "passwort", "x"), http.StatusUnauthorized, "Passwort"},
		"no address":     {sourceForm(forge, "adresse", "git.example.org"), http.StatusBadRequest, "keine Adresse eines Repos"},
		"no client":      {sourceForm(forge, "anmeldung", "oauth"), http.StatusBadRequest, "Client-ID"},
	} {
		code, body := send(t, server.URL, token, save, "", c.form)
		if code != c.code || !strings.Contains(body, c.want) || strings.Contains(body, `value="good"`) {
			t.Errorf("%s: %d, lacks %q", name, code, c.want)
		}
	}
	if body := shows(t, server, "Repo angeben"); strings.Contains(body, forge.URL+"/me") {
		t.Error("a refused source was kept")
	}

	if code, _ := send(t, server.URL, token, save, "https://evil.example", sourceForm(forge)); code != http.StatusForbidden {
		t.Error("from another site:", code)
	}
	if code, body := send(t, server.URL, token, save, "", sourceForm(forge)); code != http.StatusOK || strings.Contains(body, ">good<") {
		t.Errorf("save: %d", code)
	}
	body := shows(t, server, "<b>other 2.0</b>")
	for _, want := range []string{"noch nicht eingespielt", "unverschlüsselt", `placeholder="gesetzt"`} {
		if !strings.Contains(body, want) {
			t.Errorf("no %q", want)
		}
	}
	// The package itself is none: what became of it is said in words.
	if code, _ := send(t, server.URL, token, "/einstellungen/plugins/einspielen", "", url.Values{"name": {"other"}}); code != http.StatusOK {
		t.Error("put in place:", code)
	}
	shows(t, server, "passt nicht zu seiner Prüfsumme")
	if code, _ := send(t, server.URL, token, "/einstellungen/plugins/zurueckholen", "", url.Values{"name": {"fake"}}); code != http.StatusNotFound {
		t.Error("no version before:", code)
	}

	send(t, server.URL, token, "/einstellungen/plugins/quelle-entfernen", "", nil)
	if body := shows(t, server, "Repo angeben"); strings.Contains(body, "other 2.0") {
		t.Error("offers of a source that is gone")
	}
}

// The sign-in leads to the Git server and back; only the way back of the last
// one is taken.
func TestPluginSourceSignIn(t *testing.T) {
	server, forge := supplied(t), newForge(t)
	token := tokens[server]
	form := sourceForm(forge, "anmeldung", "oauth", "client", "id", "token", "")
	if code, body := send(t, server.URL, token, "/einstellungen/plugins/quelle", "", form); code != http.StatusOK || !strings.Contains(body, "nicht angemeldet") {
		t.Fatal(code)
	}

	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	ask := func(path, dest string) *http.Response {
		req, err := http.NewRequest(http.MethodGet, server.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.AddCookie(&http.Cookie{Name: "kontor_session", Value: token})
		if dest != "" {
			req.Header.Set("Sec-Fetch-Dest", dest)
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res
	}
	if res := ask("/einstellungen/plugins/anmelden", "image"); res.StatusCode != http.StatusForbidden {
		t.Error("as a picture:", res.StatusCode)
	}
	res := ask("/einstellungen/plugins/anmelden", "document")
	to, err := url.Parse(res.Header.Get("Location"))
	if err != nil || !strings.HasPrefix(to.String(), forge.URL+"/login/oauth/authorize?") ||
		to.Query().Get("redirect_uri") != server.URL+"/einstellungen/plugins/zurueck" {
		t.Fatalf("leads to %q %v", to, err)
	}

	back := "/einstellungen/plugins/zurueck?code=c&state="
	if res := ask(back+"other", ""); res.StatusCode != http.StatusBadRequest {
		t.Error("another state:", res.StatusCode)
	}
	if res := ask(back+url.QueryEscape(to.Query().Get("state")), ""); res.StatusCode != http.StatusSeeOther {
		t.Error("the way back:", res.StatusCode)
	}
	if body := shows(t, server, "<b>other 2.0</b>"); strings.Contains(body, "nicht angemeldet") {
		t.Error("not signed in after all")
	}
}

// Each button of a plugin leads back to the page, which shows what it did.
func TestPluginButtons(t *testing.T) {
	server := supplied(t, "last")
	shows(t, server, "<strong>fake</strong>")
	const forget = "/einstellungen/plugins/plugin/fake/vergessen"
	first := regexp.MustCompile(`<strong>(fake|last)</strong>`)
	for _, c := range []struct {
		path string
		did  func(body string) bool
	}{
		{"plugin/fake/aus", func(body string) bool { return strings.Count(body, `data-state="off">aus</span>`) == 1 }},
		{"plugin/fake/an", func(body string) bool { return !strings.Contains(body, `data-state="off">aus</span>`) }},
		{"plugin/fake/runter", func(body string) bool { return first.FindStringSubmatch(body)[1] == "last" }},
		{"plugin/fake/hoch", func(body string) bool { return first.FindStringSubmatch(body)[1] == "fake" }},
		{"plugin/fake/speichern", func(body string) bool { return strings.Contains(body, forget) }},
		{"plugin/fake/vergessen", func(body string) bool { return !strings.Contains(body, forget) }},
		{"neu-laden", first.MatchString},
	} {
		code, body := send(t, server.URL, tokens[server], "/einstellungen/plugins/"+c.path, "", url.Values{"f.pass": {"x"}})
		if code != http.StatusOK || !first.MatchString(body) || !c.did(body) {
			t.Errorf("%s: %d, the page does not show it", c.path, code)
		}
	}
}

// Too many wrong passwords are "too many requests", not "not signed in".
func TestPluginSourceThrottled(t *testing.T) {
	server, forge := supplied(t), newForge(t)
	form := sourceForm(forge, "passwort", "x")
	var code int
	var body string
	for range 6 { // one more than a sender may get wrong
		code, body = send(t, server.URL, tokens[server], "/einstellungen/plugins/quelle", "", form)
	}
	if code != http.StatusTooManyRequests || !strings.Contains(body, "Zu viele") {
		t.Errorf("%d", code)
	}
}
