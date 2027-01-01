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

// Tag rules are tried, seen with the albums they meet, staged and saved
// into kontor.yaml with the rest of the file as it was (S-05).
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
	const rest = folderLines + "# why\n"
	if err := os.WriteFile(path, []byte(rest+"tags:\n  keep: [GENRE]\nlyrics: true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	lib := library.New(albums, repos.NewMark(d), nil, rules(t))
	useSetup(t, d, lib, dir)
	lib.UseTags(settings.Tags{Keep: []string{"GENRE"}})
	server := serve(t, d, lib)
	shows, form := visit(t, server)

	shows("/einstellungen/ordner", `href="/einstellungen/tagregeln"`)
	body := shows("/einstellungen/tagregeln", "GENRE", "nur füllen", "&lt;b&gt;", "keep: [GENRE]")
	stamp := regexp.MustCompile(`name="stand" value="([0-9a-f]+)"`).FindStringSubmatch(body)
	if len(stamp) != 2 || strings.Contains(body, "Diese Regeln sind noch nicht") {
		t.Fatalf("before:\n%s", body)
	}

	const next = "tags:\n  remove: [COMMENT]\n"
	values := url.Values{"regeln": {next}, "stand": {stamp[1]}}
	code, body := send(t, server.URL, tokens[server], "/einstellungen/tagregeln", "", values)
	if code != http.StatusOK || !strings.Contains(body, "Mit diesen Regeln") || !strings.Contains(body, "immer leeren") || !strings.Contains(body, "ohne Regel") || strings.Count(body, "btn-accent") != 1 {
		t.Errorf("tried %d:\n%s", code, body)
	}
	form("/einstellungen/tagregeln-speichern", values, http.StatusOK) // not tried: shown first
	if data, _ := os.ReadFile(path); strings.Contains(string(data), "remove") {
		t.Errorf("saved without trying: %s", data)
	}
	values.Set("probiert", next)
	form("/einstellungen/tagregeln-speichern", values, http.StatusSeeOther)
	saveDraft(t, server)
	if data, _ := os.ReadFile(path); string(data) != rest+next+"lyrics: true\n" {
		t.Errorf("saved %q", data)
	}
	shows("/einstellungen/tagregeln", "Diese Regeln sind noch nicht in Kraft")

	refuses(t, server, next, stamp[1])
}

// refuses keeps rules that do not work, and rules of a file changed since, out.
func refuses(t *testing.T, server *httptest.Server, next, stamp string) {
	t.Helper()
	for text, why := range map[string]string{"keep: [A]\nremove: [a]": "there twice", "kep: [A]": "kep"} {
		code, body := send(t, server.URL, tokens[server], "/einstellungen/tagregeln", "", url.Values{"regeln": {text}})
		if code != http.StatusOK || !strings.Contains(body, "So gehen die Regeln nicht") || !strings.Contains(body, why) {
			t.Errorf("%q: %d %s", text, code, body)
		}
	}
	// The file got other rules meanwhile.
	code, body := send(t, server.URL, tokens[server], "/einstellungen/tagregeln-speichern", "", url.Values{"regeln": {next}, "probiert": {next}, "stand": {stamp}})
	if code != http.StatusOK || !strings.Contains(body, "Nicht gespeichert") {
		t.Errorf("outdated: %d %s", code, body)
	}
}

// The page lists the genres with what the rules make of them, and offers the
// run over the library only for rules in use that write.
func TestGenreRulesPage(t *testing.T) {
	d := testkit.Database(t)
	albums := repos.NewAlbums(d)
	entry := model.Entry{Album: model.Album{Folder: "Ann/Fog", Artist: "Ann", Title: "Fog", Genre: "Pop Rock; Live; Jazz", Tracks: 1}}
	if err := albums.Put([]model.Entry{entry}); err != nil {
		t.Fatal(err)
	}
	lib := library.New(albums, repos.NewMark(d), nil, rules(t))
	lib.UseTags(settings.Tags{Genres: settings.Genres{Drop: []string{"live"}}})
	server := serve(t, d, lib)
	shows, _ := visit(t, server)

	body := shows("/einstellungen/tagregeln", "3 Genres in der Bibliothek", "Pop Rock", "weglassen", "bleibt")
	if strings.Contains(body, `action="/wartung/genres"`) {
		t.Errorf("a run while read-only:\n%s", body)
	}

	values := url.Values{"regeln": {"genres:\n  map:\n    pop-rock: Rock\n"}}
	code, body := send(t, server.URL, tokens[server], "/einstellungen/tagregeln", "", values)
	if code != http.StatusOK || !strings.Contains(body, `data-state="warn">Rock<`) {
		t.Errorf("tried %d:\n%s", code, body)
	}
	values = url.Values{"regeln": {"genres:\n  map:\n    a: b\n    b: c\n"}}
	code, body = send(t, server.URL, tokens[server], "/einstellungen/tagregeln", "", values)
	if code != http.StatusOK || !strings.Contains(body, "chain") {
		t.Errorf("chain %d:\n%s", code, body)
	}
}
