package web_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/library"
	"kontor/internal/settings"
	"kontor/internal/testkit"
)

// Tag rules are tried, seen with the albums they meet, and saved into
// kontor.yaml with the rest of the file as it was (S-05).
func TestTagRulesPage(t *testing.T) {
	d := testkit.Database(t)
	albums := repos.NewAlbums(d)
	entry := model.Entry{Album: model.Album{Folder: "Ann/Fog", Artist: "Ann", Title: "Fog", Tracks: 1},
		Tracks: []model.TrackRow{{Name: "1.flac", Track: model.Track{Tags: model.Tags{"GENRE": {"<b>"}, "COMMENT": {"x"}}}}}}
	if err := albums.Put([]model.Entry{entry}); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "kontor.yaml")
	const rest = "inbox: /in\n# why\n"
	if err := os.WriteFile(path, []byte(rest+"tags:\n  keep: [GENRE]\nlyrics: true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	lib := library.New(albums, repos.NewMark(d), nil, rules(t))
	lib.UseConfig(dir)
	lib.UseTags(settings.Tags{Keep: []string{"GENRE"}})
	server := serve(t, d, lib)
	shows, form := visit(t, server)

	shows("/wartung", `href="/wartung/tagregeln"`)
	body := shows("/wartung/tagregeln", "GENRE", "nur füllen", "&lt;b&gt;", "keep: [GENRE]")
	stamp := regexp.MustCompile(`name="stand" value="([0-9a-f]+)"`).FindStringSubmatch(body)
	if len(stamp) != 2 || strings.Contains(body, "dem nächsten Start von Kontor.</p>\n") && strings.Contains(body, "Sie gelten ab") {
		t.Fatalf("before:\n%s", body)
	}

	const next = "tags:\n  remove: [COMMENT]\n"
	values := url.Values{"regeln": {next}, "stand": {stamp[1]}}
	code, body := send(t, server.URL, tokens[server], "/wartung/tagregeln", "", values)
	if code != http.StatusOK || !strings.Contains(body, "Mit diesen Regeln") || !strings.Contains(body, "immer leeren") || !strings.Contains(body, "ohne Regel") || strings.Count(body, "btn-accent") != 1 {
		t.Errorf("tried %d:\n%s", code, body)
	}
	form("/wartung/tagregeln-speichern", values, http.StatusOK) // not tried: shown first
	if data, _ := os.ReadFile(path); strings.Contains(string(data), "remove") {
		t.Errorf("saved without trying: %s", data)
	}
	values.Set("probiert", next)
	form("/wartung/tagregeln-speichern", values, http.StatusSeeOther)
	if data, _ := os.ReadFile(path); string(data) != rest+next+"lyrics: true\n" {
		t.Errorf("saved %q", data)
	}
	shows("/wartung/tagregeln", "Sie gelten ab dem nächsten Start")

	refuses(t, server, next, stamp[1])
}

// refuses keeps rules that do not work, and rules of a file changed since, out.
func refuses(t *testing.T, server *httptest.Server, next, stamp string) {
	t.Helper()
	for text, why := range map[string]string{"keep: [A]\nremove: [a]": "there twice", "kep: [A]": "kep"} {
		code, body := send(t, server.URL, tokens[server], "/wartung/tagregeln", "", url.Values{"regeln": {text}})
		if code != http.StatusOK || !strings.Contains(body, "So gehen die Regeln nicht") || !strings.Contains(body, why) {
			t.Errorf("%q: %d %s", text, code, body)
		}
	}
	// The file got other rules meanwhile.
	code, body := send(t, server.URL, tokens[server], "/wartung/tagregeln-speichern", "", url.Values{"regeln": {next}, "probiert": {next}, "stand": {stamp}})
	if code != http.StatusOK || !strings.Contains(body, "Nicht gespeichert") {
		t.Errorf("outdated: %d %s", code, body)
	}
}
