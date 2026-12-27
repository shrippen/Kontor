package web_test

import (
	"database/sql"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"kontor/internal/files"
	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

const lossySearch = `name="besser" value="1"`

// Without a plugin the page lists the lossy albums and says what lacks; an
// album is kept and brought back, from this site only (Z-12).
func TestLossyPage(t *testing.T) {
	d := testkit.Database(t)
	albums := repos.NewAlbums(d)
	if err := albums.Put([]model.Entry{{Album: model.Album{Folder: "Ann/Fog", Artist: "Ann", Title: "Fog & <Sea>", Tracks: 1},
		Tracks: []model.TrackRow{{Name: "1.mp3", Track: model.Track{Audio: model.Audio{Codec: "mpeg", Bitrate: 128}}}}}}); err != nil {
		t.Fatal(err)
	}
	server := serve(t, d, library.New(albums, repos.NewMark(d), testkit.Folders(t), rules(t)))

	for lang, want := range map[string][]string{
		"de": {"Bessere Qualität", "Fog &amp; &lt;Sea&gt;", "128 kbit/s · 1 von 1 Titeln", "fehlt ein Plugin", "So lassen"},
		"en": {"Better quality", "128 kbit/s · 1 of 1 tracks", "needs a plugin", "Keep as is"},
	} {
		_, body := get(t, server, "/wartung/qualitaet", lang)
		for _, w := range want {
			if !strings.Contains(body, w) {
				t.Errorf("%s: no %q:\n%s", lang, w, body)
			}
		}
		if strings.Contains(body, lossySearch) {
			t.Errorf("%s: a search without a plugin", lang)
		}
	}

	form := url.Values{"folder": {"Ann/Fog"}}
	if got := post(t, server, "/wartung/qualitaet/ausblenden", form, "cross-site"); got != http.StatusForbidden {
		t.Errorf("from another site: %d", got)
	}
	if got := post(t, server, "/wartung/qualitaet/ausblenden", form, "same-origin"); got != http.StatusSeeOther {
		t.Errorf("keep: %d", got)
	}
	if _, body := get(t, server, "/wartung/qualitaet", "de"); strings.Contains(body, "Ann/Fog") || !strings.Contains(body, "Ein Album so gelassen") {
		t.Errorf("kept:\n%s", body)
	}
	if got := post(t, server, "/wartung/qualitaet/einblenden", nil, "same-origin"); got != http.StatusSeeOther {
		t.Errorf("show: %d", got)
	}
	if _, body := get(t, server, "/wartung/qualitaet", "de"); !strings.Contains(body, "Ann/Fog") {
		t.Error("not back")
	}
}

// With a plugin each album has its search; with read_only the page says that
// nothing is fetched.
func TestLossyPagePlugin(t *testing.T) {
	server := supplied(t)
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(10 * time.Millisecond) {
		_, body := get(t, server, "/wartung/qualitaet", "de")
		if strings.Contains(body, lossySearch) && strings.Contains(body, "read_only ist an") {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("no search or no word of read_only:\n%s", body)
		}
	}
}

// The preview of a replacement that is not proven better says why, in both
// languages, and the button says so too (Z-12).
func TestInboxReplaceDoubts(t *testing.T) {
	server, in, d, folders := replaceWorld(t)
	watching(t, in)
	replacePreview(t, d, folders)
	doubted(t, d, folders)
	pageHas(t, server, "Trotzdem einlagern") // once the watcher saw the library

	for lang, want := range map[string][]string{
		"de": {"Dabei geht etwas verloren", "Titel fehlt im neuen Album: &lt;One&gt;", "Two sieht aus MP3 oder AAC gemacht", "Trotzdem einlagern", "verliert etwas"},
		"en": {"Something would be lost", "Title missing from the new album: &lt;One&gt;", "Two looks made from MP3 or AAC", "Store anyway", "loses something"},
	} {
		_, body := get(t, server, "/eingang", lang)
		for _, w := range want {
			if !strings.Contains(body, w) {
				t.Errorf("%s: %q missing:\n%s", lang, w, body)
			}
		}
	}
}

// The list of 7,000 albums answers within the budget.
func TestSpeedLossy(t *testing.T) {
	skipRaced(t)

	d := testkit.Database(t)
	albums := repos.NewAlbums(d)
	entries := make([]model.Entry, 0, speedAlbums)
	for i := range speedAlbums {
		entries = append(entries, model.Entry{Album: model.Album{Folder: fmt.Sprintf("Artist %d/Album %d", i%900, i),
			Artist: fmt.Sprintf("Artist %d", i%900), Title: fmt.Sprintf("Album %d", i), Codec: "flac", Tracks: 18}})
	}
	if err := albums.Put(entries); err != nil {
		t.Fatal(err)
	}
	speedCutoffs(t, d)
	speedCodecs(t, d)

	timed(t, serve(t, d, library.New(albums, repos.NewMark(d), testkit.Folders(t), rules(t))), "/wartung/qualitaet")
}

// speedCodecs makes the tracks of every third album lossy.
func speedCodecs(t *testing.T, d *sql.DB) {
	t.Helper()
	const query = `INSERT INTO tracks (folder, name, disc, track, title, artist, length_ms, codec, bitrate, sample_rate, bit_depth, pictures, lyrics, problem)
		SELECT f.folder, f.name, 1, 1, 'T', 'A', 1000, IIF(a.rowed % 3 = 0, 'mpeg', 'flac'), 128 + a.rowed % 3, 44100, 0, 0, 0, ''
		FROM files f JOIN (SELECT folder, row_number() OVER (ORDER BY folder) AS rowed FROM albums) a USING (folder)`
	if _, err := d.Exec(query); err != nil {
		t.Fatal(err)
	}
}

// doubted stores the preview of replaceWorld again as a current one, which
// clears the inbox, with two doubts.
func doubted(t *testing.T, d *sql.DB, folders files.Folders) {
	t.Helper()
	changes := change.New(repos.NewChanges(d), repos.NewMark(d), apply.New(folders, apply.Writable), folders)
	list, err := changes.List(1)
	if err != nil || len(list) != 1 {
		t.Fatalf("%d changes %v", len(list), err)
	}
	planned, err := changes.Get(list[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	planned = plan.Clear(planned, "preview/Sea", time.Now())
	planned.Doubts = []model.Doubt{{Kind: model.DoubtLost, Name: "<One>"}, {Kind: model.DoubtFake, Name: "Two"}}
	if _, err := changes.Preview(planned, model.OriginOwner); err != nil {
		t.Fatal(err)
	}
	// A folder nobody checked for damage is not ready to be stored.
	matches := repos.NewMatches(d)
	found, err := matches.All()
	if err != nil {
		t.Fatal(err)
	}
	sea := found["preview/Sea"]
	sea.Damaged = []model.Damaged{}
	if err := matches.Set(sea); err != nil {
		t.Fatal(err)
	}
	// Newer than any search the watcher makes meanwhile.
	if _, err := d.Exec("UPDATE changes SET created = created + 3600"); err != nil {
		t.Fatal(err)
	}
}
