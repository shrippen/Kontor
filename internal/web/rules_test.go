package web_test

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"kontor/internal/db"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/library"
)

// Other rules are tried on the library without a change (S-02): what moves,
// what would collide, and why rules do not work.
func TestTryRules(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	albums := repos.NewAlbums(d)
	tags := model.Tags{"ALBUM": {"Fog"}, "ALBUMARTIST": {"Ann"}, "TITLE": {"<i>A</i>"}, "DATE": {"2001"}}
	entry := model.Entry{Album: model.Album{Folder: "Ann/[2001] Fog", Tracks: 1}, Tracks: []model.TrackRow{{Name: "x.flac", Track: model.Track{Tags: tags}}}}
	if err := albums.Put([]model.Entry{entry}); err != nil {
		t.Fatal(err)
	}
	server := serve(t, d, library.New(albums, repos.NewMark(d), nil, rules(t)))

	if _, body := get(t, server, "/wartung/regeln", "de"); !strings.Contains(body, "path: $albumartist/[$year] $album/$title") {
		t.Error("the rules in use are missing:", body)
	}
	try := func(text string) string {
		t.Helper()
		code, body := send(t, server.URL, tokens[server], "/wartung/regeln", "", url.Values{"regeln": {text}})
		if code != http.StatusOK {
			t.Fatal(code, body)
		}
		return body
	}
	body := try("paths:\r\n  rules:\r\n    - path: $albumartist/$album/$title\r\n")
	for _, want := range []string{"Heutige Regeln: 1 von 1", "Diese Regeln: 0 von 1", "<span>Fog</span>", "&lt;i&gt;A&lt;_i&gt;.flac", "bleibt"} {
		if !strings.Contains(body, want) {
			t.Errorf("no %q in %s", want, body)
		}
	}
	if body := try("rules: [{path: a/$nonsense}]"); !strings.Contains(body, "So gehen die Regeln nicht") || !strings.Contains(body, "nonsense") {
		t.Error(body)
	}
}

// Rules that were tried are saved in kontor.yaml and count from the next start;
// not when the file got others meanwhile, nor rules that do not work.
func TestSaveRules(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	dir := t.TempDir()
	path := filepath.Join(dir, "kontor.yaml")
	const inUse = "paths:\n  # mine\n  rules:\n    - path: $albumartist/[$year] $album/$title\n"
	if err := os.WriteFile(path, []byte("inbox: /in\n"+inUse+"\nlyrics: true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	lib := library.New(repos.NewAlbums(d), repos.NewMark(d), nil, rules(t))
	lib.UseConfig(dir)
	server := serve(t, d, lib)

	_, body := get(t, server, "/wartung/regeln", "de")
	stamp := regexp.MustCompile(`name="stand" value="([0-9a-f]+)"`).FindStringSubmatch(body)
	if len(stamp) != 2 || !strings.Contains(body, "# mine") || strings.Contains(body, "Sie gelten ab dem nächsten Start") {
		t.Fatal(body)
	}
	const other = "paths:\n  rules:\n    - path: $albumartist/$album/$title\n"
	form := url.Values{"regeln": {other}, "stand": {stamp[1]}}
	if _, body := send(t, server.URL, tokens[server], "/wartung/regeln", "", form); !strings.Contains(body, "In kontor.yaml speichern") {
		t.Error("tried rules cannot be saved:", body)
	}
	save := func(text string) (int, string) {
		return send(t, server.URL, tokens[server], "/wartung/regeln-speichern", "", url.Values{"regeln": {text}, "stand": {stamp[1]}})
	}
	if _, body := save("rules: [{path: a/$nonsense}]"); !strings.Contains(body, "So gehen die Regeln nicht") {
		t.Error("wrong rules:", body)
	}
	if code, body := save(other); code != http.StatusOK || !strings.Contains(body, "Sie gelten ab dem nächsten Start") {
		t.Error("no word of the restart:", code, body)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "inbox: /in\n"+other+"\nlyrics: true\n" {
		t.Errorf("%q %v", data, err)
	}
	if _, body := save(inUse); !strings.Contains(body, "Nicht gespeichert") {
		t.Error("an old form was saved:", body)
	}
	if err := os.WriteFile(path, []byte("\"paths\":\n  max_name: 90\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, body := get(t, server, "/wartung/regeln", "de"); !strings.Contains(body, "nicht lesen: Eine Einstellung") {
		t.Error("the rules in use pass for those of the file:", body)
	}
}

// Rules are tried on a full library within a second: it is a click, not a
// page that is only opened.
func TestSpeedRules(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	albums := repos.NewAlbums(d)
	entries := make([]model.Entry, 0, speedAlbums)
	for i := range speedAlbums {
		entry := model.Entry{Album: model.Album{Folder: fmt.Sprintf("Artist %d/Album %d", i%900, i), Tracks: 12}}
		for n := range 12 {
			entry.Tracks = append(entry.Tracks, model.TrackRow{Name: fmt.Sprintf("%02d.flac", n), Number: n + 1, Track: model.Track{Tags: model.Tags{
				"ALBUM": {fmt.Sprintf("Album %d", i)}, "ALBUMARTIST": {fmt.Sprintf("Artist %d", i%900)}, "TITLE": {"Harbour"}, "DATE": {"2001"}, "LYRICS": {strings.Repeat("la la la\n", 200)}}}})
		}
		entries = append(entries, entry)
	}
	if err := albums.Put(entries); err != nil {
		t.Fatal(err)
	}
	server := serve(t, d, library.New(albums, repos.NewMark(d), nil, rules(t)))
	form := url.Values{"regeln": {"rules: [{path: '$albumartist/$year $album%aunique{}/$title'}]"}}

	start := time.Now()
	if code, body := send(t, server.URL, tokens[server], "/wartung/regeln", "", form); code != http.StatusOK || !strings.Contains(body, "Diese Regeln: 0 von") {
		t.Error(code, body[:min(len(body), 2000)])
	}
	took := time.Since(start)
	t.Log(took)
	if took > time.Second*raceSlowdown {
		t.Errorf("took %v", took)
	}
}
