package web_test

import (
	"context"
	"fmt"
	"html"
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
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// lyricsSite serves one album: "Harbour" without words, "Tide" with a .txt.
// It returns the pages and the album's directory.
// more are albums beside it, each with a .txt.
func lyricsSite(t *testing.T, more ...string) (*httptest.Server, string) {
	t.Helper()
	d, folders := testkit.Database(t), testkit.Folders(t)
	dir := filepath.Join(folders[model.RootLibrary], "Ann/Sea")
	for i, title := range []string{"Harbour", "Tide"} {
		testkit.Audio(t, filepath.Join(dir, title+".flac"), model.Tags{"ALBUM": {"Sea"}, "ALBUMARTIST": {"Ann"},
			"ARTIST": {"Ann"}, "TITLE": {title}, "TRACKNUMBER": {fmt.Sprint(i + 1)}})
	}
	if err := os.WriteFile(filepath.Join(dir, "Tide.txt"), []byte("low water"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, album := range more {
		other := filepath.Join(folders[model.RootLibrary], album)
		if strings.HasPrefix(album, bare) {
			testkit.Audio(t, filepath.Join(other, "Harbour.flac"), model.Tags{"ALBUM": {album}, "ALBUMARTIST": {"Ann"}, "ARTIST": {"Ann"}, "TITLE": {"Harbour"}})
			continue
		}
		testkit.Audio(t, filepath.Join(other, "One.flac"), model.Tags{"ALBUM": {album}, "ALBUMARTIST": {"Ann"}, "TITLE": {"One"}})
		if err := os.WriteFile(filepath.Join(other, "One.txt"), []byte("high water"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	lib := library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t))
	care := albumCareOf(t, d, lib, folders)
	if _, err := lib.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	server, _ := serveInbox(t, d, lib, folders, nil)
	runs := jobs.New() // converting goes through the runs over many albums
	care.UseRuns(repos.NewChanges(d), runs)
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { runs.Serve(ctx); close(done) }()
	t.Cleanup(func() { stop(); <-done })
	until(t, runs.Serving)
	return server, dir
}

// page gets a page that is there.
func page(t *testing.T, server *httptest.Server, path string) string {
	t.Helper()
	code, body := get(t, server, path, "de")
	if code != http.StatusOK {
		t.Fatalf("%s: %d\n%s", path, code, body)
	}
	return html.UnescapeString(body)
}

var stamp = regexp.MustCompile(`name="(?:s\.[^"]*|stand)" value="([0-9a-f]+)"`)

func stampOf(t *testing.T, body string) string {
	t.Helper()
	found := stamp.FindStringSubmatch(body)
	if found == nil {
		t.Fatalf("no stamp:\n%s", body)
	}
	return found[1]
}

func fileIs(t *testing.T, path, want string) {
	t.Helper()
	until(t, func() bool {
		data, err := os.ReadFile(path)
		return err == nil && string(data) == want
	})
}

// The album's lyrics: search, look, say yes, take back. An unsure text is not
// ticked.
func TestLyricsPage(t *testing.T) {
	server, dir := lyricsSite(t)
	const at = "/liedtexte/Ann/Sea"
	if body := page(t, server, "/album/Ann/Sea"); !strings.Contains(body, `href="`+at+`"`) {
		t.Errorf("the album does not lead to its lyrics")
	}
	if code := post(t, server, "/liedtexte-suchen/Ann/Sea", url.Values{}, "same-origin"); code != http.StatusSeeOther {
		t.Fatalf("search: %d", code)
	}
	var body string
	until(t, func() bool { body = page(t, server, at); return strings.Contains(body, "found words") })
	if !strings.Contains(body, "unsicher") || strings.Contains(body, "checked") {
		t.Errorf("an unsure text:\n%s", body)
	}

	yes := url.Values{"ja": {"Harbour.flac"}, "s.Harbour.flac": {stampOf(t, body)}}
	if code := post(t, server, "/liedtexte-schreiben/Ann/Sea", yes, "same-origin"); code != http.StatusSeeOther {
		t.Fatalf("write: %d", code)
	}
	fileIs(t, filepath.Join(dir, "Harbour.lrc"), "[00:01.00]found words")
	until(t, func() bool { return strings.Contains(page(t, server, at), "Letzte Änderung zurücknehmen") })

	if code := post(t, server, "/liedtexte-schreiben/Ann/Sea", yes, "cross-site"); code != http.StatusForbidden {
		t.Errorf("another site: %d", code)
	}
}

func TestLyricsMark(t *testing.T) {
	server, _ := lyricsSite(t)
	const to = "/liedtexte-instrumental/Ann/Sea"
	post(t, server, to, url.Values{"instrumental": {"1"}}, "same-origin")
	if body := page(t, server, "/liedtexte/Ann/Sea"); strings.Count(body, ">Mit Gesang<") != 2 || strings.Contains(body, "Liedtexte suchen") {
		t.Errorf("the album is not marked:\n%s", body)
	}
	post(t, server, to, url.Values{"datei": {"Tide.flac"}}, "same-origin")
	if body := page(t, server, "/liedtexte/Ann/Sea"); strings.Count(body, ">Mit Gesang<") != 1 {
		t.Errorf("the track stays marked:\n%s", body)
	}
}

// The preview keeps what was shifted in the field: a second one does not shift
// again. A bad time is named and cannot be written.
func TestLyricsEditor(t *testing.T) {
	server, dir := lyricsSite(t)
	const at = "/liedtext"
	body := page(t, server, at+"/Ann/Sea?datei=Harbour.flac")
	form := url.Values{"datei": {"Harbour.flac"}, "stand": {stampOf(t, body)}, "text": {"[00:05.00]a\r\n[00:09.00]b"}, "um": {"-6"}}
	send := func(path string) (int, string) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPost, server.URL+path, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Accept-Language", "de")
		req.AddCookie(&http.Cookie{Name: "kontor_session", Value: tokens[server]})
		return replied(t, req)
	}

	code, got := send(at + "/Ann/Sea")
	if code != http.StatusOK || !strings.Contains(got, "[00:00.00]a\n[00:03.00]b</textarea>") || !strings.Contains(got, `name="um" value=""`) {
		t.Errorf("preview: %d\n%s", code, got)
	}
	form.Set("text", "[00:99.00]a")
	form.Set("um", "")
	if _, got = send(at + "/Ann/Sea"); !strings.Contains(got, "unlesbare Zeit") || strings.Contains(got, "liedtext-speichern") {
		t.Errorf("a bad time:\n%s", got)
	}

	form.Set("text", "[00:00.00]a\r\n[00:03.00]b")
	// The album lacks lyrics still, so the page can lead on from there.
	if code, to := postLocation(t, server, "/liedtext-speichern/Ann/Sea", form); code != http.StatusSeeOther || to != "/liedtexte/Ann/Sea?fund=nolyrics" {
		t.Fatalf("save: %d to %s", code, to)
	}
	fileIs(t, filepath.Join(dir, "Harbour.lrc"), "[00:00.00]a\n[00:03.00]b\n")
}

// The .txt are shown with their text before they become .lrc (Y-06).
func TestLyricsPlain(t *testing.T) {
	server, dir := lyricsSite(t)
	const at = "/wartung/liedtexte"
	body := page(t, server, at)
	if !strings.Contains(body, "Tide.txt") || !strings.Contains(body, "low water") {
		t.Fatalf("the list:\n%s", body)
	}
	yes := url.Values{"ja": {"Ann/Sea"}, "s.Ann/Sea": {stampOf(t, body)}}
	if code := post(t, server, at, yes, "same-origin"); code != http.StatusSeeOther {
		t.Fatalf("convert: %d", code)
	}
	fileIs(t, filepath.Join(dir, "Tide.lrc"), "low water")
	until(t, func() bool { return strings.Contains(page(t, server, at), "Keine .txt") })
}

// listed is a ticked album of the plain lyrics with its stamp.
var listed = regexp.MustCompile(`name="s\.([^"]+)" value="([0-9a-f]+)"`)

// The .txt of picked albums go through the run over many albums: it is one
// line of the history and is taken back at once (L-07).
func TestLyricsPlainPicked(t *testing.T) {
	server, dir := lyricsSite(t, "Ann/Wind")
	const at = "/wartung/liedtexte?auswahl=1"
	if body := page(t, server, at); strings.Contains(body, "Tide.txt") {
		t.Errorf("nothing is picked:\n%s", body)
	}
	post(t, server, "/auswahl", url.Values{"album": {"Ann/Sea", "Ann/Wind"}, "wie": {"dazu"}}, "same-origin")
	body := page(t, server, at)
	yes := url.Values{}
	for _, found := range listed.FindAllStringSubmatch(body, -1) {
		yes.Add("ja", found[1])
		yes.Set("s."+found[1], found[2])
	}
	if code := post(t, server, "/wartung/liedtexte", yes, "same-origin"); code != http.StatusSeeOther {
		t.Fatalf("convert: %d", code)
	}
	var run string
	until(t, func() bool {
		body = page(t, server, "/durchgang")
		found := regexp.MustCompile(`name="durchgang" value="(\d+)"`).FindStringSubmatch(body)
		if found != nil {
			run = found[1]
		}
		return found != nil
	})
	if history := page(t, server, "/verlauf"); !strings.Contains(history, "Liedtexte von 2 Alben geschrieben") {
		t.Errorf("the history:\n%s", history)
	}

	post(t, server, "/durchgang/zurueck", url.Values{"durchgang": {run}, "confirm": {"1"}}, "same-origin")
	fileIs(t, filepath.Join(dir, "Tide.txt"), "low water")
	until(t, func() bool {
		_, err := os.Stat(filepath.Join(dir, "Tide.lrc"))
		return os.IsNotExist(err)
	})
}

// One search for all picked albums; what it found is listed by album (L-07).
func TestLyricsSearchPicked(t *testing.T) {
	server, _ := lyricsSite(t)
	const at = "/auswahl/liedtexte"
	post(t, server, "/auswahl", url.Values{"album": {"Ann/Sea"}, "wie": {"dazu"}}, "same-origin")
	if body := page(t, server, "/bibliothek"); !strings.Contains(body, `href="`+at+`"`) || !strings.Contains(body, "/wartung/liedtexte?auswahl=1") {
		t.Errorf("the pick does not lead to its lyrics:\n%s", body)
	}
	if code := post(t, server, at, url.Values{}, "same-origin"); code != http.StatusSeeOther {
		t.Fatalf("search: %d", code)
	}
	until(t, func() bool { return strings.Contains(page(t, server, at), `href="/liedtexte/Ann/Sea"`) })
	if code := post(t, server, at, url.Values{}, "cross-site"); code != http.StatusForbidden {
		t.Errorf("another site: %d", code)
	}
}

// One button writes the sure texts of all picked albums, in one run; unsure
// ones wait for the album's page.
func TestLyricsWriteSure(t *testing.T) {
	const at, write = "/auswahl/liedtexte", "/auswahl/liedtexte/schreiben"
	server, dir := lyricsSite(t, bare+"Wind")
	post(t, server, "/auswahl", url.Values{"album": {"Ann/Sea", bare + "Wind"}, "wie": {"dazu"}}, "same-origin")
	post(t, server, at, url.Values{}, "same-origin")
	until(t, func() bool {
		body := page(t, server, at)
		return strings.Contains(body, `href="/liedtexte/Ann/Sea"`) && strings.Contains(body, "1 sicheren Text schreiben")
	})

	if code := post(t, server, write, url.Values{}, "cross-site"); code != http.StatusForbidden {
		t.Errorf("another site: %d", code)
	}
	if code := post(t, server, write, sentBy(page(t, server, at), write), "same-origin"); code != http.StatusSeeOther {
		t.Fatalf("write: %d", code)
	}
	until(t, func() bool {
		return strings.Contains(page(t, server, "/durchgang"), "Geschrieben: 1 von 1 Alben.")
	})
	fileIs(t, filepath.Join(dir, "..", "..", bare+"Wind", "Harbour.lrc"), "[00:01.00]sure words")
	if _, err := os.Stat(filepath.Join(dir, "Harbour.lrc")); !os.IsNotExist(err) {
		t.Errorf("an unsure text was written: %v", err)
	}
	if body := page(t, server, at); strings.Contains(body, write) {
		t.Errorf("nothing sure is left:\n%s", body)
	}
}

// The number of texts found is what the search found: writing them and another
// pick change nothing.
func TestLyricsFoundStays(t *testing.T) {
	const at, write = "/auswahl/liedtexte", "/auswahl/liedtexte/schreiben"
	server, _ := lyricsSite(t, bare+"Wind", bare+"Night")
	post(t, server, "/auswahl", url.Values{"album": {bare + "Wind"}, "wie": {"dazu"}}, "same-origin")
	post(t, server, at, url.Values{}, "same-origin")
	until(t, searched(t, server, write))

	const found = "Gefundene Texte: 1."
	if body := page(t, server, at); !strings.Contains(body, found) {
		t.Fatalf("after the search:\n%s", body)
	}
	post(t, server, write, sentBy(page(t, server, at), write), "same-origin")
	until(t, func() bool {
		return strings.Contains(page(t, server, "/durchgang"), "Geschrieben: 1 von 1 Alben.")
	})
	if body := page(t, server, at); !strings.Contains(body, found) {
		t.Errorf("after writing:\n%s", body)
	}
	post(t, server, "/auswahl", url.Values{"album": {bare + "Night"}, "wie": {"dazu"}}, "same-origin")
	if body := page(t, server, at); !strings.Contains(body, "Letzte Suche: ") || !strings.Contains(body, found) {
		t.Errorf("after another pick:\n%s", body)
	}
}

// A search stopped in its first album says that it asked about none.
func TestLyricsStoppedAtOnce(t *testing.T) {
	const at = "/auswahl/liedtexte"
	server, _ := lyricsSite(t, bare+"Slow")
	post(t, server, "/auswahl", url.Values{"album": {bare + "Slow"}, "wie": {"dazu"}}, "same-origin")
	// Stopped before it began, a search leaves nothing: then it is asked again.
	until(t, func() bool {
		post(t, server, at+"/stopp", url.Values{}, "same-origin")
		if strings.Contains(page(t, server, at), "Durchsuchte Alben: 0.") {
			return true
		}
		post(t, server, at, url.Values{}, "same-origin")
		return false
	})
}

// 3000 albums with plain lyrics.
func TestSpeedPlain(t *testing.T) {
	skipRaced(t)

	d, folders := testkit.Database(t), testkit.Folders(t)
	text := strings.Repeat("a line of a song\n", 60)
	var entries []model.Entry
	for i := range 3000 {
		e := model.Entry{Plain: model.Plain{Convert: 1}, Others: []model.File{{Name: "01.txt"}},
			Lyrics: []model.LyricFile{{Name: "01.txt", Text: text, Clear: true}}, Tracks: []model.TrackRow{{Name: "01.flac"}}}
		e.Album.Folder, e.Album.Title = fmt.Sprintf("Ann/%04d", i), "Sea"
		entries = append(entries, e)
	}
	if err := repos.NewAlbums(d).Put(entries); err != nil {
		t.Fatal(err)
	}
	server, _ := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)
	timed(t, server, "/wartung/liedtexte")
}
