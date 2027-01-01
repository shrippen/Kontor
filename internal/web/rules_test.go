package web_test

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// Other rules are tried on the library without a change (S-02): what moves,
// what would collide, and why rules do not work.
func TestTryRules(t *testing.T) {
	d := testkit.Database(t)
	albums := repos.NewAlbums(d)
	tags := model.Tags{"ALBUM": {"Fog"}, "ALBUMARTIST": {"Ann"}, "TITLE": {"<i>A</i>"}, "DATE": {"2001"}}
	entry := model.Entry{Album: model.Album{Folder: "Ann/[2001] Fog", Artist: "Ann", Title: "Fog", Tracks: 1}, Tracks: []model.TrackRow{{Name: "x.flac", Track: model.Track{Tags: tags}}}}
	if err := albums.Put([]model.Entry{entry}); err != nil {
		t.Fatal(err)
	}
	server := serve(t, d, library.New(albums, repos.NewMark(d), nil, rules(t)))

	if _, body := get(t, server, "/einstellungen/pfade", "de"); !strings.Contains(body, "path: $albumartist/[$year] $album/$title") {
		t.Error("the rules in use are missing:", body)
	} else {
		inOrder(t, body, ">Fog</a></h2>", "Heute", "Ann/[2001] Fog", "Mit diesen Regeln", "bleibt", `<details class="fold"><summary>Abschnitt als Text`, "<textarea")
	}
	try := func(text string) string {
		t.Helper()
		code, body := send(t, server.URL, tokens[server], "/einstellungen/pfade", "", url.Values{"regeln": {text}})
		if code != http.StatusOK {
			t.Fatal(code, body)
		}
		return body
	}
	body := try("paths:\r\n  rules:\r\n    - path: $albumartist/$album/$title\r\n")
	for _, want := range []string{"Heutige Regeln: 1 von 1", "Diese Regeln: 0 von 1", "&lt;i&gt;A&lt;_i&gt;.flac"} {
		if !strings.Contains(body, want) {
			t.Errorf("no %q in %s", want, body)
		}
	}
	const move = "Ann/[2001] Fog → Ann/<ins>Fog</ins>"
	inOrder(t, body, ">Fog</a></h2>", "Ann/<ins>Fog</ins>", ">Fog</a>", move)
	if folders, err := albums.Folders(); err != nil || !slices.Equal(folders, []string{"Ann/[2001] Fog"}) {
		t.Errorf("trying moved an album: %v, %v", folders, err)
	}
	if body := try("rules: [{path: a/$nonsense}]"); !strings.Contains(body, "So gehen die Regeln nicht") || !strings.Contains(body, "nonsense") || !strings.Contains(body, `<details class="fold" open>`) {
		t.Error(body)
	}
}

// The page shows an album of each kind, an invented one where there is none,
// with the rule that placed it, and which rules never do.
func TestRuleExamples(t *testing.T) {
	d := testkit.Database(t)
	server := serve(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), nil, rules(t)))
	const text = "paths:\n  rules:\n    - when: {comp: '1'}\n      path: Sampler/$album/$title\n" +
		"    - when: {comp: '1'}\n      path: b/$title\n    - path: $albumartist/$album/$title\n"
	_, body := send(t, server.URL, tokens[server], "/einstellungen/pfade", "", url.Values{"regeln": {text}})
	inOrder(t, body,
		"Album", "erfunden", "Nordlicht/Salzwiesen/Ebbe.flac", "Nr. 3 · ohne Bedingung",
		"Single oder EP", "Mehrere Discs", "Sampler", "Sampler/Küstenfunk/Ebbe.flac", "Nr. 1 · <code>comp: 1</code>", "Soundtrack",
		"Regel 2 (comp: 1) greift nie: Regel 1 kommt zuerst")
}

// Rules that were tried are staged, saved with the draft and count from the next
// start; not when the file got others meanwhile, nor rules that do not work.
func TestStageRules(t *testing.T) {
	d := testkit.Database(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "kontor.yaml")
	const inUse = "paths:\n  # mine\n  rules:\n    - path: $albumartist/[$year] $album/$title\n"
	if err := os.WriteFile(path, []byte(folderLines+inUse+"\nlyrics: true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	lib := library.New(repos.NewAlbums(d), repos.NewMark(d), nil, rules(t))
	useSetup(t, d, lib, dir)
	server := serve(t, d, lib)

	_, body := get(t, server, "/einstellungen/pfade", "de")
	stamp := regexp.MustCompile(`name="stand" value="([0-9a-f]+)"`).FindStringSubmatch(body)
	if len(stamp) != 2 || !strings.Contains(body, "# mine") || strings.Contains(body, "Diese Regeln sind noch nicht in Kraft") {
		t.Fatal(body)
	}
	const other = "paths:\n  rules:\n    - path: $albumartist/$album/$title\n"
	form := url.Values{"regeln": {other}, "stand": {stamp[1]}}
	if _, body := send(t, server.URL, tokens[server], "/einstellungen/pfade", "", form); !strings.Contains(body, ">Vormerken</button>") {
		t.Error("tried rules cannot be staged:", body)
	}
	fileHolds(t, path, inUse) // trying writes nothing
	stage := func(text string) (int, string) {
		return send(t, server.URL, tokens[server], "/einstellungen/pfade-speichern", "", url.Values{"regeln": {text}, "probiert": {text}, "stand": {stamp[1]}})
	}
	if _, body := stage("rules: [{path: a/$nonsense}]"); !strings.Contains(body, "So gehen die Regeln nicht") {
		t.Error("wrong rules:", body)
	}
	if code, body := stage(other); code != http.StatusOK || !strings.Contains(body, "Diese Regeln sind noch nicht in Kraft") {
		t.Error("no word of the restart:", code, body)
	}
	fileHolds(t, path, inUse) // kept for saving, no more
	saveDraft(t, server)
	if data, err := os.ReadFile(path); err != nil || string(data) != folderLines+other+"\nlyrics: true\n" {
		t.Errorf("%q %v", data, err)
	}
	if _, body := stage(inUse); !strings.Contains(body, "Nicht gespeichert") {
		t.Error("an old form was staged:", body)
	}
	if err := os.WriteFile(path, []byte(folderLines+"\"paths\":\n  max_name: 90\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, body := get(t, server, "/einstellungen/pfade", "de"); !strings.Contains(body, "nicht lesen: Eine Einstellung") {
		t.Error("the rules in use pass for those of the file:", body)
	}
}

// Only what the field shows is staged: rules changed since they were tried
// are tried first, also without scripts.
func TestStageWhatShows(t *testing.T) {
	d := testkit.Database(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "kontor.yaml")
	const inUse = "paths:\n  rules:\n    - path: $albumartist/[$year] $album/$title\n"
	if err := os.WriteFile(path, []byte(folderLines+inUse), 0o600); err != nil {
		t.Fatal(err)
	}
	lib := library.New(repos.NewAlbums(d), repos.NewMark(d), nil, rules(t))
	useSetup(t, d, lib, dir)
	server := serve(t, d, lib)
	_, body := get(t, server, "/einstellungen/pfade", "de")
	stamp := regexp.MustCompile(`name="stand" value="([0-9a-f]+)"`).FindStringSubmatch(body)
	if len(stamp) != 2 {
		t.Fatal(body)
	}

	const tried = "paths:\n  rules:\n    - path: $albumartist/$album/$title"
	const typed = "paths:\n  rules:\n    - path: $albumartist/$year/$album/$title"
	_, body = send(t, server.URL, tokens[server], "/einstellungen/pfade", "", url.Values{"regeln": {tried}, "stand": {stamp[1]}})
	inOrder(t, body, `name="probiert" hidden>`, `form="rules-form" formaction="/einstellungen/pfade-speichern#ergebnis"`, `id="rules-form"`, `name="regeln"`)
	if n := strings.Count(body, "btn-accent"); n != 1 {
		t.Errorf("%d yellow buttons, want 1", n)
	}
	if strings.Count(body, `name="regeln"`) != 1 {
		t.Error("more than what shows can be sent:", body)
	}

	stage := url.Values{"regeln": {strings.ReplaceAll(typed, "\n", "\r\n")}, "probiert": {tried}, "stand": {stamp[1]}}
	_, body = send(t, server.URL, tokens[server], "/einstellungen/pfade-speichern", "", stage)
	inOrder(t, body, `id="ergebnis"`, "seit dem Ausprobieren geändert", "Diese Regeln", `name="probiert" hidden>`+"\n"+typed)
	fileHolds(t, path, inUse)
	stage.Set("probiert", typed)
	send(t, server.URL, tokens[server], "/einstellungen/pfade-speichern", "", stage)
	saveDraft(t, server)
	fileHolds(t, path, "$year/$album")
}

func fileHolds(t *testing.T, path, text string) {
	t.Helper()
	if data, err := os.ReadFile(path); err != nil || !strings.Contains(string(data), text) {
		t.Errorf("%s: %q %v", path, data, err)
	}
}

// Rules are tried on a full library within a second: it is a click, not a
// page that is only opened.
func TestSpeedRules(t *testing.T) {
	skipRaced(t)

	d := testkit.Database(t)
	albums := repos.NewAlbums(d)
	entries := make([]model.Entry, 0, speedAlbums)
	for i := range speedAlbums {
		entry := model.Entry{Album: model.Album{Folder: fmt.Sprintf("Artist %d/Album %d", i%900, i), Title: fmt.Sprintf("Album %d", i), Tracks: 12}}
		for n := range 12 {
			entry.Tracks = append(entry.Tracks, model.TrackRow{Name: fmt.Sprintf("%02d.flac", n), Number: n + 1, Track: model.Track{Tags: model.Tags{
				"ALBUM": {fmt.Sprintf("Album %d", i)}, "ALBUMARTIST": {fmt.Sprintf("Artist %d", i%900)}, "TITLE": {"Harbour"}, "DATE": {"2001"}, "LYRICS": {strings.Repeat("la la la\n", 200)}}}})
		}
		entries = append(entries, entry)
	}
	if err := albums.Put(entries); err != nil {
		t.Fatal(err)
	}
	lib := library.New(albums, repos.NewMark(d), nil, rules(t))
	pulse := repos.NewPulse(d)
	defer pulse.Close()
	queue := jobs.New()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go queue.Serve(ctx)
	lib.UseJobs(queue, pulse.Beat)
	server := serve(t, d, lib)

	// The page is not held up by the example, which comes once it is there.
	within(t, "the rules, first opened", pageBudget, func() { get(t, server, "/einstellungen/pfade", "de") })
	until(t, func() bool {
		_, body := get(t, server, "/einstellungen/pfade", "de")
		return strings.Contains(body, `<h2><a href="/album/`)
	})
	timed(t, server, "/einstellungen/pfade")
	form := url.Values{"regeln": {"rules: [{path: '$albumartist/$year $album%aunique{}/$title'}]"}}

	within(t, "trying rules", time.Second, func() {
		if code, body := send(t, server.URL, tokens[server], "/einstellungen/pfade", "", form); code != http.StatusOK || !strings.Contains(body, "Diese Regeln: 0 von") {
			t.Error(code, body[:min(len(body), 2000)])
		}
	})
}
