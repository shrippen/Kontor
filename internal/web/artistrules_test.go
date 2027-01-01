package web_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/repos"
	"kontor/internal/services/library"
	"kontor/internal/settings"
	"kontor/internal/testkit"
	"kontor/internal/wrkit"
)

// The rules of the artist names are tried on the artists of the kept
// answers, staged and saved into kontor.yaml; wrong ones are refused.
func TestArtistRulesPage(t *testing.T) {
	d := testkit.Database(t)
	release, err := wrkit.ParseRelease([]byte(`{"id":"r","artist-credit":[{"name":"Česká filharmonie","artist":{"id":"c","name":"Česká filharmonie","country":"CZ",
		"aliases":[{"locale":"en","type":"Artist name","primary":true,"name":"Czech Philharmonic"}]}}],"media":[{"tracks":[{"position":1,"title":"One"}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	kept, err := json.Marshal(release)
	if err != nil {
		t.Fatal(err)
	}
	answers := repos.NewAnswers(d)
	if err := answers.Set(model.AnswersRelease, "r", string(kept), time.Now()); err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "kontor.yaml")
	const rest = folderLines
	if err := os.WriteFile(path, []byte(rest), 0o600); err != nil {
		t.Fatal(err)
	}
	lib := library.New(repos.NewAlbums(d), repos.NewMark(d), nil, rules(t))
	useSetup(t, d, lib, dir)
	lib.UseReleases(nil, settings.DefaultArtistLanguage(), plan.TagRules{})
	lib.UseAnswers(answers)
	server := serve(t, d, lib)
	shows, form := visit(t, server)

	shows("/einstellungen/ordner", `href="/einstellungen/kuenstlernamen"`)
	body := shows("/einstellungen/kuenstlernamen", "Czech Philharmonic", "CZ", "default: en")
	stamp := regexp.MustCompile(`name="stand" value="([0-9a-f]+)"`).FindStringSubmatch(body)
	if len(stamp) != 2 || strings.Contains(body, "Diese Regeln sind noch nicht") {
		t.Fatalf("before:\n%s", body)
	}

	const next = "artist_language:\n  countries: {CZ: original}\n"
	values := url.Values{"regeln": {next}, "stand": {stamp[1]}}
	code, body := send(t, server.URL, tokens[server], "/einstellungen/kuenstlernamen", "", values)
	if code != http.StatusOK || !strings.Contains(body, "Mit diesen Regeln") || !strings.Contains(body, "data-state=\"warn\">Česká filharmonie") {
		t.Errorf("tried %d:\n%s", code, body)
	}
	form("/einstellungen/kuenstlernamen-speichern", values, http.StatusOK) // not tried: shown first
	if data, _ := os.ReadFile(path); string(data) != rest {
		t.Errorf("saved without trying: %s", data)
	}
	values.Set("probiert", next)
	form("/einstellungen/kuenstlernamen-speichern", values, http.StatusSeeOther)
	saveDraft(t, server)
	if data, _ := os.ReadFile(path); string(data) != rest+next {
		t.Errorf("saved %q", data)
	}
	shows("/einstellungen/kuenstlernamen", "Diese Regeln sind noch nicht in Kraft")

	refusesNames(t, server, next, stamp[1])
}

// refusesNames keeps rules that do not work, and rules of a file changed since,
// out.
func refusesNames(t *testing.T, server *httptest.Server, next, stamp string) {
	t.Helper()
	for text, why := range map[string]string{"default: de": "default", "countries: {UK: en}": "UK", "en": "section now", "defualt: en": "defualt"} {
		code, body := send(t, server.URL, tokens[server], "/einstellungen/kuenstlernamen", "", url.Values{"regeln": {text}})
		if code != http.StatusOK || !strings.Contains(body, "So gehen die Regeln nicht") || !strings.Contains(body, why) {
			t.Errorf("%q: %d %s", text, code, body)
		}
	}
	code, body := send(t, server.URL, tokens[server], "/einstellungen/kuenstlernamen-speichern", "", url.Values{"regeln": {next}, "probiert": {next}, "stand": {stamp}})
	if code != http.StatusOK || !strings.Contains(body, "Nicht gespeichert") {
		t.Errorf("outdated: %d %s", code, body)
	}
}
