package web

import (
	"errors"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"kontor/internal/i18n"
	"kontor/internal/settings"
)

// Every fault of the settings names its fields, and its words say the same as
// its kind, as only they are left after a takeback.
func TestPlainFaults(t *testing.T) {
	const music = "inbox: /m/in\nlibrary: /m/lib\ntrash: /m/trash\n"
	book := func(name, rest string) string { return "  - { name: " + name + ", kind: audiobook, " + rest + " }\n" }
	shelf := "libraries:\n" + book("A", "library: /b/a, trash: /b/ta")
	oidc := "oidc: { client_id: k, issuer: "
	met := map[settings.FaultKind]bool{"slow": true} // needs a disk that hangs
	for text, c := range map[string]struct {
		kind   settings.FaultKind
		fields string
	}{
		"sure: 12":                                           {"sure", "sure"},
		"quiet_for: 1s":                                      {"quiet", "quiet_for"},
		"scan_every: 1s":                                     {"scan", "scan_every"},
		"loudness_target: 0":                                 {"target", "loudness_target"},
		"answers_for: -1h":                                   {"answers", "answers_for misses_for"},
		"search_again: []":                                   {"again", "search_again"},
		"search_again: [1s]":                                 {"again", "search_again"},
		"lyrics_sources: [x]":                                {"sources", "lyrics_sources"},
		"report: x":                                          {"report", "report"},
		"check_hours: 02:00-02:00":                           {"hours", "check_hours"},
		"check_hours: x":                                     {"hours", "check_hours"},
		"prefer_release: { status: [x] }":                    {"status", "prefer_release.status"},
		"prefer_release: { format: [x] }":                    {"format", "prefer_release.format"},
		"prefer_release: { country: [x] }":                   {"country", "prefer_release.country"},
		"prefer_release: { date: x }":                        {"date", "prefer_release.date"},
		"navidrome: http://u@x":                              {"navidrome.login", "navidrome"},
		"navidrome: x":                                       {"navidrome", "navidrome"},
		"navidrome_library: 0":                               {"navidrome.library", "navidrome_library"},
		"musicbrainz: { url: x }":                            {"mb.url", "musicbrainz.url"},
		"musicbrainz: { per_second: 2 }":                     {"mb.public", "musicbrainz.per_second"},
		"musicbrainz: { per_second: 0 }":                     {"mb.pace", "musicbrainz.per_second"},
		"musicbrainz: { per_second: 1.5 }":                   {"mb.pace", "musicbrainz.per_second"},
		"concerts: { latitude: 1 }":                          {"place", "concerts.latitude concerts.longitude"},
		"concerts: { latitude: x }":                          {"place", "concerts.latitude"},
		"concerts: 1":                                        {"place", "concerts.latitude concerts.longitude"},
		"concerts: {latitude: 99,longitude: 1}":              {"latitude", "concerts.latitude"},
		"concerts: {latitude: 1,longitude: 999}":             {"longitude", "concerts.longitude"},
		"concerts: {latitude: 1,longitude: 1,radius_km: -1}": {"radius", "concerts.radius_km"},
		"trusted_proxies: [0.0.0.0/0]":                       {"proxy.all", "trusted_proxies"},
		"trusted_proxies: [x]":                               {"proxy", "trusted_proxies"},
		"oidc: { client_id: k }":                             {"oidc", "oidc.issuer oidc.client_id oidc.url"},
		oidc + "x, url: 'https://k.org' }":                   {"issuer", "oidc.issuer"},
		oidc + "'https://a.org', url: x }":                   {"url", "oidc.url"},
		"libraries:\n" + book("''", "library: /b/a"):         {"lib.name", "libraries.0.name"},
		"libraries:\n" + book("a/b", "library: /b/a"):        {"lib.slash", "libraries.0.name"},
		shelf + book("A", "library: /b/b, trash: /b/tb"):     {"lib.twice", "libraries.0.name libraries.1.name"},
		"libraries:\n  - { name: A, kind: x }":               {"lib.kind", ""},
		"libraries:\n" + book("A", "audible: x"):             {"lib.audible", "libraries.0.audible"},
		shelf + book("B", "library: /c/a, trash: /b/tb"):     {"lib.inbox", "libraries.0.library libraries.1.library"},
		"libraries:\n" + book("A", "library: a, trash: /t"):  {"absolute", "libraries.0.library"},
		shelf + book("B", "library: /b/b, trash: /b/a/t"):    {"nested", "libraries.1.trash libraries.0.library"},
		"artist_images: /m/lib/art":                          {"nested", "artist_images library"},
		"artist_images: /m/in":                               {"nested", ""}, // either lies in the other
		"artist_images: art":                                 {"absolute", "artist_images"},
		"backup: x":                                          {"absolute", "backup"},
		"backup: /m/lib/x":                                   {"in.backup", "backup library"},
		"backup: /m":                                         {"in.backup", ""}, // which of the three is random
		shelf + "backup: /b/a/x":                             {"in.backup", "backup libraries.0.library"},
		"database_copy: x":                                   {"absolute", "database_copy"},
		"database_copy: CONFIG/backups":                      {"copy.first", "database_copy"},
		"database_copy: /m/lib/x":                            {"copy.in", "database_copy library"},
	} {
		dir := t.TempDir()
		_, err := settings.Check(dir, []byte(music+strings.Replace(text, "CONFIG", dir, 1)))
		var fault *settings.Fault
		if !errors.As(err, &fault) {
			t.Errorf("%q: no fault: %v", text, err)
			continue
		}
		met[fault.Kind] = true
		if fault.Kind != c.kind || c.fields != "" && !slices.Equal(fault.Fields, strings.Fields(c.fields)) {
			t.Errorf("%q: %s %q, want %s %q", text, fault.Kind, fault.Fields, c.kind, c.fields)
		}
		if w, _ := wordingOf(fault.Error()); w == nil || w.key != "problem.set."+string(c.kind) {
			t.Errorf("%q: %q says another than %s", text, fault, c.kind)
		}
	}
	everyKind(t, met)
}

// everyKind wants each kind of fault among those met, and a sentence for it.
func everyKind(t *testing.T, met map[settings.FaultKind]bool) {
	t.Helper()
	source, err := os.ReadFile("../settings/fault.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range regexp.MustCompile(`FaultKind = "([^"]+)"`).FindAllStringSubmatch(string(source), -1) {
		if !met[settings.FaultKind(kind[1])] {
			t.Errorf("no case for the kind %s", kind[1])
		}
		if key := "problem.set." + kind[1]; i18n.T("de", key) == key {
			t.Errorf("no sentence %s", key)
		}
	}
}
