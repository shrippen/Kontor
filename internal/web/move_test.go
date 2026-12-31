package web_test

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"kontor/internal/files"
	"kontor/internal/files/apply"
	"kontor/internal/i18n"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/albumcare"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// move asks for a preview and returns its page.
func (w manyWorld) move(t *testing.T, form url.Values) string {
	t.Helper()
	if _, at := postLocation(t, w.server, "/umzug", form); at != "/durchgang" {
		t.Fatal(at)
	}
	return w.stage(t, albumcare.StagePlanned)
}

// The ways to a move lead to one preview, which tells of Navidrome; the run
// is one to take back (S-03).
func TestMovePages(t *testing.T) {
	w := manyAlbums(t)

	// The album page and the picked albums offer it.
	_, album := get(t, w.server, "/album/Ann/%5B2001%5D%20Fog", "de")
	inOrder(t, album, `action="/umzug"`, `name="album" value="Ann/[2001] Fog"`, "Umziehen")
	_, wall := get(t, w.server, "/bibliothek", "de")
	inOrder(t, wall, `action="/umzug"`, `name="wahl"`)

	preview := w.move(t, url.Values{"wahl": {"1"}})
	inOrder(t, preview, "3 Alben ziehen um", "Navidrome kann nach einem Umzug Wiedergabezahlen verlieren", "Umziehen", "nur Dateinamen", "1 Titel", "1.flac", "One.flac")
	if w.care.Many().Stage != albumcare.StagePlanned {
		t.Fatal("the preview wrote")
	}

	done := w.write(t, preview)
	inOrder(t, done, "Umgezogen: 3 von 3 Alben", "Alle dieses Durchgangs zurücknehmen (3)")
	if _, err := os.Stat(filepath.Join(w.dir, "Ann/[2001] Fog/One.flac")); err != nil {
		t.Fatal(err)
	}

	// Nothing is left to move, and the history takes it all back.
	again := w.move(t, url.Values{"album": {"Ann/[2001] Fog"}})
	inOrder(t, again, "Nichts zieht um")
	_, history := get(t, w.server, "/verlauf", "de")
	inOrder(t, history, "verschoben")
	_, ask := postBody(t, w.server, "/durchgang/zurueck", url.Values{"durchgang": {"1"}})
	inOrder(t, ask, "Durchgang zurücknehmen?", "Ja, alle zurücknehmen")
	postLocation(t, w.server, "/durchgang/zurueck", url.Values{"durchgang": {"1"}, "confirm": {"1"}})
	inOrder(t, w.stage(t, albumcare.StageDone), "Zurückgenommen: 3 von 3 Alben")
	if _, err := os.Stat(filepath.Join(w.dir, "Ann/[2001] Fog/1.flac")); err != nil {
		t.Fatal(err)
	}
}

// A change of tags that puts albums elsewhere offers the move (T-04).
func TestMoveAfterTags(t *testing.T) {
	w := manyAlbums(t)
	w.send(t, url.Values{"leeren": {"GENRE"}, "neu.name": {"album"}, "neu.wert": {"Same"}})
	done := w.write(t, w.stage(t, albumcare.StagePlanned))
	inOrder(t, done, "3 Alben gehören jetzt in einen anderen Ordner", `action="/umzug"`, `name="album" value="Ann/[2001] Fog"`, "Umzug ansehen")
}

// From the maintenance the owner ticks what to move; an album that did not
// follow a special rule is never ticked for him.
func TestMoveFromUpkeep(t *testing.T) {
	d := testkit.Database(t)
	albums := repos.NewAlbums(d)
	entries := []model.Entry{{Album: model.Album{Folder: "A/Fog", Artist: "A", Title: "Fog"}}, {Album: model.Album{Folder: "B/Seed", Artist: "B", Title: "Seed"}}}
	if err := albums.Put(entries); err != nil {
		t.Fatal(err)
	}
	if err := albums.SetWanted(map[string]model.Wanted{"A/Fog": {Path: "A/New"}, "B/Seed": {Path: "Soundtracks/Seed", Rule: "albumtypes: soundtrack"}}); err != nil {
		t.Fatal(err)
	}
	lib := library.New(albums, repos.NewMark(d), nil, rules(t))
	server := serve(t, d, lib)
	runs := jobs.New()
	albumCareOf(t, d, lib, nil).UseRuns(repos.NewChanges(d), runs)
	serveRuns(t, runs) // else no move is offered

	_, folders := get(t, server, "/wartung?art=folder", "de")
	inOrder(t, folders, `action="/umzug"`, `name="album" value="A/Fog" checked`, "Gewählte ansehen", `name="art" value="folder"`)
	_, special := get(t, server, "/wartung?art=rule", "de")
	inOrder(t, special, `name="album" value="B/Seed">`, "Gewählte ansehen")
	if strings.Contains(special, "checked") || strings.Contains(special, `name="art"`) {
		t.Error("a special rule is chosen by itself:", special)
	}
}

// A move that stopped is told after a start, and can go on or be dropped.
func TestMoveUnfinished(t *testing.T) {
	w := manyAlbums(t)
	items := []model.Relocating{{Run: 1, Folder: "Ann/[2001] Fog", State: model.MoveWaiting}}
	if err := w.moves.SetMoves(items); err != nil {
		t.Fatal(err)
	}

	_, page := get(t, w.server, "/durchgang", "de")
	inOrder(t, page, "Ein Umzug ist unterbrochen: 1 Album fehlt", `action="/umzug/weiter"`, "Fortsetzen", `action="/umzug/verwerfen"`)
	_, care := get(t, w.server, "/wartung", "de")
	inOrder(t, care, "Ein Umzug ist unterbrochen", `href="/durchgang"`)

	postLocation(t, w.server, "/umzug/verwerfen", nil)
	if _, page = get(t, w.server, "/durchgang", "de"); strings.Contains(page, "unterbrochen") {
		t.Error("still there:", page)
	}
}

// The preview of moving a full collection answers within the budget.
func TestSpeedMove(t *testing.T) {
	skipRaced(t)

	d := testkit.Database(t)
	folders := testkit.Folders(t)
	albums := repos.NewAlbums(d)
	entries := speedLibrary(t, folders)
	if err := albums.Put(entries); err != nil {
		t.Fatal(err)
	}

	lib := library.New(albums, repos.NewMark(d), folders, rules(t))
	care := albumCareOf(t, d, lib, folders)
	server := serve(t, d, lib)
	queue, runs := jobs.New(), jobs.New()
	ctx, stop := context.WithCancel(context.Background())
	var served sync.WaitGroup
	served.Go(func() { queue.Serve(ctx) })
	served.Go(func() { runs.Serve(ctx) })
	t.Cleanup(func() { stop(); served.Wait() })
	lib.UseChanges(change.New(repos.NewChanges(d), repos.NewMark(d), apply.New(folders, apply.Writable), folders), queue)
	care.UseRuns(repos.NewChanges(d), runs)
	until(t, runs.Serving)

	within(t, "asking for the move of all", pageBudget, func() {
		postLocation(t, server, "/umzug", url.Values{"alle": {"1"}})
	})
	for end := time.Now().Add(time.Minute); care.Many().Stage != albumcare.StagePlanned; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("no preview")
		}
	}
	if n := len(care.Many().Moves); n != speedAlbums {
		t.Fatalf("%d albums in the preview: %+v", n, care.Many().Skipped[:min(3, len(care.Many().Skipped))])
	}
	timed(t, server, "/durchgang")
	timed(t, server, "/durchgang?seite=3")
}

// speedLibrary writes an album of one file each, which the move reads from
// the disk, and returns what a scan would have said of them.
func speedLibrary(t *testing.T, folders files.Folders) []model.Entry {
	t.Helper()
	out := make([]model.Entry, 0, speedAlbums)
	for i := range speedAlbums {
		folder := fmt.Sprintf("Artist %d/Album %d", i%900, i)
		file := filepath.Join(folders[model.RootLibrary], folder, "1.flac")
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(file)
		if err != nil {
			t.Fatal(err)
		}
		tags := model.Tags{"ALBUM": {fmt.Sprint(i)}, "ALBUMARTIST": {fmt.Sprint(i % 900)}, "TITLE": {"One"}, "DATE": {"2001"}}
		out = append(out, model.Entry{Album: model.Album{Folder: folder, Title: fmt.Sprint(i), Artist: fmt.Sprint(i % 900)},
			Tracks: []model.TrackRow{{Name: "1.flac", Track: model.Track{Size: info.Size(), Changed: info.ModTime(), Tags: tags}}}})
	}
	return out
}

// The preview names the empty folders that stay, and why an album is left out
// for its disc folders.
func TestMoveTells(t *testing.T) {
	for _, lang := range []i18n.Lang{i18n.German, "en"} {
		for _, why := range []string{"divided", "merged"} {
			if key := "many.why." + why; i18n.T(lang, key) == key {
				t.Error(lang, "lacks", key)
			}
		}
	}

	w := manyAlbums(t)
	if err := os.Rename(filepath.Join(w.dir, "Ann/[2001] Fog"), filepath.Join(w.dir, "Ann/Old")); err != nil {
		t.Fatal(err)
	}
	if _, err := w.lib.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(w.dir, "Ann/Old/Scans"), 0o755); err != nil {
		t.Fatal(err)
	}
	inOrder(t, w.move(t, url.Values{"album": {"Ann/Old"}}), "1 Titel", "Leerer Ordner bleibt: ", "Scans")
}
