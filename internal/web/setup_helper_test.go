package web_test

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"kontor/internal/repos"
	"kontor/internal/services/library"
	"kontor/internal/services/setup"
)

// folderLines are what kontor.yaml has to have.
const folderLines = "inbox: /m/in\nlibrary: /m/lib\ntrash: /m/trash\n"

// setups holds what changes the settings of each library; a test with a
// kontor.yaml of its own makes it with useSetup before it serves.
var setups = map[*library.Service]*setup.Service{}

// restarts counts how often each was to start Kontor anew.
var restarts = map[*setup.Service]*int{}

// setupAs changes what the settings of a test are made of, before useSetup.
var setupAs = map[*testing.T]func(*setup.Parts){}

// useSetup has the pages change the kontor.yaml in dir.
func useSetup(t *testing.T, d *sql.DB, lib *library.Service, dir string, env ...string) *setup.Service {
	t.Helper()
	store, count := repos.NewSecrets(d), 0
	given := func(name string) string {
		for i := 0; i+1 < len(env); i += 2 {
			if env[i] == name {
				return env[i+1]
			}
		}
		return ""
	}
	keys := setup.NewRing([]string{"KONTOR_LASTFM_KEY", "KONTOR_OIDC_SECRET"}, given, given("KONTOR_SECRET_KEY"), store)
	parts := setup.Parts{Dir: dir, Store: store, Keys: keys, Restart: func() { count++ }}
	if change := setupAs[t]; change != nil {
		change(&parts)
	}
	out := setup.New(parts)
	lib.UseConfig(out)
	keep(t, setups, lib, out)
	keep(t, restarts, out, &count)
	return out
}

// setupFor is that of a library, on a plain kontor.yaml if the test has none.
func setupFor(t *testing.T, d *sql.DB, lib *library.Service) *setup.Service {
	t.Helper()
	if out := setups[lib]; out != nil {
		return out
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "kontor.yaml"), []byte(folderLines), 0o600); err != nil {
		t.Fatal(err)
	}
	store := repos.NewSecrets(d)
	return setup.New(setup.Parts{Dir: dir, Store: store, Keys: setup.NewRing(nil, func(string) string { return "" }, "", store), Restart: func() {}})
}

var draftStamp = regexp.MustCompile(`name="stand" value="(\d+)"`)

// saveDraft saves what the pages have gathered, with the password.
func saveDraft(t *testing.T, server *httptest.Server) string {
	t.Helper()
	_, body := get(t, server, "/einstellungen/speichern", "de")
	stamp := draftStamp.FindStringSubmatch(body)
	if stamp == nil {
		t.Fatal("nothing to save:", body)
	}
	code, body := send(t, server.URL, tokens[server], "/einstellungen/speichern", "", url.Values{"stand": {stamp[1]}, "passwort": {password}})
	if code != http.StatusOK {
		t.Fatal(code, body)
	}
	return body
}
