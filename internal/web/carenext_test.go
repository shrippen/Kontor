package web_test

import (
	"context"
	"html"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"kontor/internal/files"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// Folders whose names need escaping, in the order of the list.
const (
	firstAlbum  = "Ann/A #1?"
	secondAlbum = "Ann/B two"
	thirdAlbum  = "Ann/C"
)

// careSite has three albums without cover, year and lyrics; the second has a
// release at MusicBrainz.
func careSite(t *testing.T) *httptest.Server {
	t.Helper()
	d := testkit.Database(t)
	albums := repos.NewAlbums(d)
	server := serve(t, d, library.New(albums, repos.NewMark(d), testkit.Folders(t), rules(t)))
	entries := []model.Entry{
		credit(thirdAlbum, "Ann", annID, groupID(3)),
		credit(firstAlbum, "Ann", annID, groupID(1)),
		credit(secondAlbum, "Ann", annID, groupID(2)),
	}
	entries[2].Album.ReleaseID = groupID(9)
	if err := albums.Put(entries); err != nil {
		t.Fatal(err)
	}
	return server
}

var careLine = regexp.MustCompile(`(?s)<div class="btn-row care-next">.*?</div>`)

// told is the line on what follows, "" for none.
func told(t *testing.T, server *httptest.Server, path string) string {
	t.Helper()
	_, body := get(t, server, path, "de")
	return html.UnescapeString(careLine.FindString(body))
}

func inPath(folder string) string { return (&url.URL{Path: folder}).EscapedPath() }

// Each row of the finding does its first step: a search by POST, else a link.
func TestUpkeepActs(t *testing.T) {
	server := careSite(t)
	for kind, want := range map[string][]string{
		"cover": {`action="/albumcover-suchen/` + inPath(firstAlbum) + `"`, `action="/albumcover-suchen/` + inPath(thirdAlbum) + `"`,
			`>Cover suchen<span class="sr-only"> ` + firstAlbum + `</span></button>`},
		"nolyrics": {`action="/liedtexte-suchen/` + inPath(firstAlbum) + `"`, `>Liedtexte suchen<span`},
		"year": {`href="/abgleich/` + inPath(secondAlbum) + `?fund=year">Mit MusicBrainz abgleichen<span`,
			`href="/tags/` + inPath(firstAlbum) + `?fund=year">Tags ändern<span`},
	} {
		_, body := get(t, server, "/wartung?art="+kind, "de")
		body = html.UnescapeString(body)
		for _, part := range want {
			if !strings.Contains(body, html.UnescapeString(part)) {
				t.Errorf("%s: no %s in\n%s", kind, part, body)
			}
		}
		if strings.Contains(body, "btn-accent btn-sm\">Cover suchen") {
			t.Errorf("%s: a yellow button in the list", kind)
		}
	}
}

// Only a file that can be renamed has the button, and only while writing is on.
func TestUpkeepActEnding(t *testing.T) {
	d := testkit.Database(t)
	folders := testkit.Folders(t)
	lib := library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t))
	server, in := serveInbox(t, d, lib, folders, nil)
	album := filepath.Join(folders[model.RootLibrary], "Ann/Fog")
	testkit.Audio(t, filepath.Join(album, "1.flac"), model.Tags{"ALBUM": {"Fog"}, "ALBUMARTIST": {"Ann"}})
	if err := os.Rename(filepath.Join(album, "1.flac"), filepath.Join(album, "1.mp3")); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}

	const button = `name="album" value="Ann/Fog"><button class="btn btn-outline btn-sm">Endung berichtigen<span`
	if _, body := get(t, server, "/wartung?art=ending", "de"); strings.Contains(body, button) {
		t.Error("offered while read-only")
	}
	watching(t, in)
	until(t, queues[in].Serving)
	_, body := get(t, server, "/wartung?art=ending", "de")
	if !strings.Contains(body, `action="/wartung/endungen"`) || !strings.Contains(body, button) {
		t.Errorf("no button:\n%s", body)
	}
}

// Loudness of one album is asked right in the list.
// One run measures at a time: a button per album would drop the one before.
func TestUpkeepActLoudness(t *testing.T) {
	server, _ := loudSite(t)
	has(t, server, "/wartung?art=loudness", `name="alle" value="1"`)
	if _, body := get(t, server, "/wartung?art=loudness", "de"); strings.Contains(body, `name="folder" value="Ann/Fog"`) {
		t.Error("a button for one album")
	}
}

// An album in two findings goes on in the one it came from.
func TestCareNextTwoFindings(t *testing.T) {
	server, _, _ := editServer(t, func(dir string) {
		for folder, tags := range map[string]model.Tags{"A": {}, "B": {"DATE": {"1999"}}, "D": {"ALBUMARTIST": {"Ann"}}} {
			tags["ALBUM"], tags["TITLE"] = []string{folder}, []string{"One"}
			testkit.Audio(t, filepath.Join(dir, "../../Zoe", folder, "1.flac"), tags)
		}
	})

	has(t, server, "/wartung?art=nopath", `href="/tags/Zoe/A?fund=nopath"`)
	if line := told(t, server, "/tags/Zoe/A?fund=nopath"); !strings.Contains(line, `href="/tags/Zoe/B?fund=nopath"`) {
		t.Errorf("came from the path: %q", line)
	}
	if line := told(t, server, "/tags/Zoe/A?fund=year"); !strings.Contains(line, `href="/tags/Zoe/D?fund=year"`) {
		t.Errorf("came from the year: %q", line)
	}
	if line := told(t, server, "/albumcover/Zoe/A"); !strings.Contains(line, "Kein Cover") {
		t.Errorf("no cover: %q", line)
	}
	if line := told(t, server, "/tags/Zoe/D?fund=nopath"); !strings.Contains(line, "btn-accent") {
		t.Errorf("out of the finding it came from: %q", line)
	}
}

// The next album is the one after this in the finding, at its end the first.
func TestCareNext(t *testing.T) {
	server := careSite(t)
	for name, c := range map[string]struct{ page, next string }{
		"cover":   {"/albumcover/" + inPath(firstAlbum), "/albumcover/" + inPath(secondAlbum)},
		"wrap":    {"/albumcover/" + inPath(thirdAlbum), "/albumcover/" + inPath(firstAlbum)},
		"lyrics":  {"/liedtexte/" + inPath(secondAlbum), "/liedtexte/" + inPath(thirdAlbum)},
		"compare": {"/abgleich/" + inPath(secondAlbum), "/tags/" + inPath(thirdAlbum) + "?fund=year"},
		"tags":    {"/tags/" + inPath(firstAlbum), "/abgleich/" + inPath(secondAlbum) + "?fund=year"},
	} {
		line := told(t, server, c.page)
		if !strings.Contains(line, "noch 2. Nächstes:") || !strings.Contains(line, `href="`+html.UnescapeString(c.next)+`"`) {
			t.Errorf("%s: %q, want the way to %s", name, line, c.next)
		}
		if strings.Contains(line, "btn-accent") {
			t.Errorf("%s: yellow before it is done", name)
		}
	}
	if line := told(t, server, "/albumcover/"+inPath(firstAlbum)); !strings.Contains(line, "Kein Cover: noch 2.") || !strings.Contains(line, `href="/wartung?art=cover#liste"`) {
		t.Errorf("cover: %q", line)
	}
}

// With no other album left, the line says so once this one is done; an album
// that is not in the finding and did nothing gets none.
func TestCareNextNone(t *testing.T) {
	d := testkit.Database(t)
	albums := repos.NewAlbums(d)
	server := serve(t, d, library.New(albums, repos.NewMark(d), testkit.Folders(t), rules(t)))
	alone := credit("Ann/Fog", "Ann", annID, groupID(1))
	if err := albums.Put([]model.Entry{alone}); err != nil {
		t.Fatal(err)
	}
	if line := told(t, server, "/albumcover/Ann/Fog"); line != "" {
		t.Errorf("alone and not done: %q", line)
	}
	if line := told(t, server, "/wartung/endungen?album=Ann%2FFog"); !strings.Contains(line, "Kein weiteres Album: Falsche Dateiendung") {
		t.Errorf("done: %q", line)
	}
}

// While the page waits there is no line.
func TestCareNextWaits(t *testing.T) {
	d := testkit.Database(t)
	albums := repos.NewAlbums(d)
	lib := library.New(albums, repos.NewMark(d), testkit.Folders(t), rules(t))
	server := serve(t, d, lib)
	// Nobody serves the queue of the searches: a search stays waiting.
	lib.UsePictures(library.Pictures{Offers: repos.NewOffers(d), Answers: repos.NewAnswers(d), Sources: &services{}, Looks: jobs.New()})
	if err := albums.Put([]model.Entry{credit("Ann/Fog", "Ann", annID, groupID(1)), credit("Ann/Tide", "Ann", annID, groupID(2))}); err != nil {
		t.Fatal(err)
	}

	if told(t, server, coverAt) == "" {
		t.Fatal("no line before the search")
	}
	post(t, server, "/albumcover-suchen/Ann/Fog", nil, "same-origin")
	_, body := get(t, server, coverAt, "de")
	if !strings.Contains(body, "data-await") {
		t.Fatalf("not waiting:\n%s", body)
	}
	if careLine.MatchString(body) {
		t.Error("told while waiting")
	}
}

// Once the cover is written the next album is the step to take, in yellow.
func TestCareNextAfterCover(t *testing.T) {
	server, _, write := pictureSite(t, &services{}, func(folders files.Folders) {
		for _, name := range []string{"Fog", "Tide"} {
			testkit.Audio(t, filepath.Join(folders[model.RootLibrary], "Ann", name, "1.flac"), model.Tags{"ALBUM": {name}, "ALBUMARTIST": {"Ann"}, "TITLE": {"One"}})
		}
	})
	write()
	upload(t, server, "/albumcover-hochladen/Ann/Fog", square(t, 3))
	found := offered(t, settled(t, server, coverAt), "cover", "Hochgeladen")
	sent(t, server, "/albumcover-waehlen/Ann/Fog", url.Values{"cover": found})
	id := changeInput.FindStringSubmatch(settled(t, server, coverAt))
	if id == nil {
		t.Fatal("no preview")
	}
	at := sent(t, server, "/albumcover-schreiben/Ann/Fog", url.Values{"change": {id[1]}})
	body := settled(t, server, at)

	line := html.UnescapeString(careLine.FindString(body))
	if !strings.Contains(line, "Kein Cover: noch 1. Nächstes:") || !strings.Contains(line, `class="btn btn-accent btn-sm" href="/albumcover/Ann/Tide"`) {
		t.Errorf("done: %q", line)
	}
	if n := strings.Count(body, "btn-accent"); n != 1 {
		t.Errorf("%d yellow buttons:\n%s", n, body)
	}
}

// A plain lyrics file is converted on its album's page, reached from the row.
func TestUpkeepActPlain(t *testing.T) {
	d := testkit.Database(t)
	folders := testkit.Folders(t)
	album := filepath.Join(folders[model.RootLibrary], "Ann/Fog")
	testkit.Audio(t, filepath.Join(album, "01.flac"), model.Tags{"ALBUM": {"Fog"}, "ALBUMARTIST": {"Ann"}, "TITLE": {"One"}})
	if err := os.WriteFile(filepath.Join(album, "01.txt"), []byte("la"), 0o644); err != nil {
		t.Fatal(err)
	}
	lib := library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t))
	if _, err := lib.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	has(t, serve(t, d, lib), "/wartung?art=plain", `href="/wartung/liedtexte?album=Ann%2FFog">In .lrc umwandeln<span`)
}

// The year written, the page of the tags goes on to the next album without one.
func TestCareNextAfterTags(t *testing.T) {
	server, in, _ := editServer(t, func(dir string) {
		testkit.Audio(t, filepath.Join(dir, "../../Zoe/Tide/1.flac"), model.Tags{"ALBUM": {"Tide"}, "ALBUMARTIST": {"Zoe"}, "TITLE": {"One"}})
	})
	watching(t, in)
	until(t, queues[in].Serving)

	_, body := get(t, server, editPath, "de")
	form := editForm(body)
	form.Set("a.DATE", "1999")
	postLocation(t, server, editPath, form)
	body = editShows(t, server, "In die Dateien schreiben")
	_, at := postLocation(t, server, "/tags-schreiben/Ann%20B/Fog%20%231", editForm(body))
	body = settled(t, server, at)

	line := html.UnescapeString(careLine.FindString(body))
	if !strings.Contains(line, "noch 1. Nächstes:") || !strings.Contains(line, `class="btn btn-accent btn-sm" href="/tags/Zoe/Tide?fund=`) {
		t.Errorf("done: %q at %s", line, at)
	}
	if n := strings.Count(body, "btn-accent"); n != 1 {
		t.Errorf("%d yellow buttons", n)
	}
}
