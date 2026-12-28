package web_test

import (
	"context"
	"database/sql"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kontor/internal/drivers/ffmpeg"
	"kontor/internal/files"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/albumcare"
	"kontor/internal/services/books"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

func player(t *testing.T) *ffmpeg.Player {
	t.Helper()
	program, err := ffmpeg.New(ffmpeg.Program)
	if err != nil {
		t.Skip("no ffmpeg")
	}
	out := ffmpeg.NewPlayer(program)
	t.Cleanup(out.Stop)
	return out
}

// hearFolder is a folder of the inbox with a disc, a file that is no music and
// a link out of the inbox.
const hearFolder = "prepare/Tones"

func hearInbox(t *testing.T) (*httptest.Server, string) {
	t.Helper()
	d, folders := testkit.Database(t), testkit.Folders(t)
	dir := filepath.Join(folders[model.RootInbox], hearFolder)
	toneFile(t, filepath.Join(dir, plainTrack), "flac", "Plain", "1")
	toneFile(t, filepath.Join(dir, "CD2", oddTrack), "alac", "Odd", "2")
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "secret.flac")
	toneFile(t, outside, "flac", "Secret", "3")
	if err := os.Symlink(outside, filepath.Join(dir, "out.flac")); err != nil {
		t.Fatal(err)
	}
	if err := repos.NewMatches(d).Set(model.Found{Folder: hearFolder, Searched: time.Now()}); err != nil {
		t.Fatal(err)
	}
	server, in := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)
	in.UsePlayer(player(t))
	return server, dir
}

func inboxTone(folder, file string) string {
	return "/ton/eingang?" + url.Values{"ordner": {folder}, "datei": {file}}.Encode()
}

// hideTracks puts music where nobody may hear it from: below hidden names, and
// behind a link to another folder of the inbox.
func hideTracks(t *testing.T, dir string) {
	t.Helper()
	for _, name := range []string{"._01.flac", ".hid/01.flac", ".kontor-x/01.flac", "../Other/01.flac"} {
		toneFile(t, filepath.Join(dir, name), "flac", "Hidden", "1")
	}
	if err := os.Symlink("../Other/01.flac", filepath.Join(dir, "other.flac")); err != nil {
		t.Fatal(err)
	}
}

// What lies in a folder of the inbox is heard, and nothing else.
func TestInboxTone(t *testing.T) {
	server, dir := hearInbox(t)
	hideTracks(t, dir)
	file, err := os.ReadFile(filepath.Join(dir, plainTrack))
	if err != nil {
		t.Fatal(err)
	}

	res, body := hear(t, server, http.MethodGet, inboxTone(hearFolder, plainTrack), "bytes=10-19")
	if res.StatusCode != 206 || string(body) != string(file[10:20]) || res.Header.Get("Content-Type") != "audio/flac" {
		t.Errorf("range: %d %s", res.StatusCode, res.Header.Get("Content-Type"))
	}
	res, body = hear(t, server, http.MethodGet, inboxTone(hearFolder, "CD2/"+oddTrack)+"&ab=30", "")
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "audio/mpeg" || len(body) == 0 {
		t.Errorf("converted: %d %s", res.StatusCode, body)
	}

	for name, path := range map[string]string{
		"unknown folder":   inboxTone("prepare", "Tones/"+plainTrack),
		"dots as folder":   inboxTone(hearFolder+"/../Tones", plainTrack),
		"dots as the file": inboxTone(hearFolder, "../Tones/"+plainTrack),
		"absolute":         inboxTone(hearFolder, filepath.Join(dir, plainTrack)),
		"no music":         inboxTone(hearFolder, "notes.txt"),
		"link out":         inboxTone(hearFolder, "out.flac"),
		"nothing":          "/ton/eingang",
		"hidden file":      inboxTone(hearFolder, "._01.flac"),
		"hidden folder":    inboxTone(hearFolder, ".hid/01.flac"),
		"our own folder":   inboxTone(hearFolder, ".kontor-x/01.flac"),
		"link to another":  inboxTone(hearFolder, "other.flac"),
	} {
		if res, body := hear(t, server, http.MethodGet, path, ""); res.StatusCode != 404 {
			t.Errorf("%s: %d %.80s", name, res.StatusCode, body)
		}
	}

	req, _ := http.NewRequest(http.MethodGet, server.URL+inboxTone(hearFolder, plainTrack), nil)
	res, err = http.DefaultTransport.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusSeeOther {
		t.Errorf("unsigned: %d", res.StatusCode)
	}

	// Stored or moved meanwhile: the bar learns that it is gone.
	if err := os.Remove(filepath.Join(dir, plainTrack)); err != nil {
		t.Fatal(err)
	}
	if res, _ := hear(t, server, http.MethodHead, inboxTone(hearFolder, plainTrack), ""); res.StatusCode != 404 {
		t.Errorf("gone: %d", res.StatusCode)
	}
}

func inboxList(folder string) string {
	return "/ton/eingang/titel?" + url.Values{"ordner": {folder}}.Encode()
}

// The list of a folder is fetched apart from its page.
func TestInboxList(t *testing.T) {
	server, _ := hearInbox(t)
	has(t, server, "/eingang", `data-load="/ton/eingang/titel?ordner=prepare%2FTones"`, "Titel anhören")

	res, body := hear(t, server, http.MethodGet, inboxList(hearFolder), "")
	text := html.UnescapeString(string(body))
	if res.StatusCode != 200 {
		t.Fatal(res.StatusCode, text)
	}
	inOrder(t, text, `data-queue="`, `data-play="0"`, plainTrack, `data-play="1"`, "CD2/"+oddTrack)
	for _, not := range []string{"out.flac", "Secret", "notes.txt", "<html"} {
		if strings.Contains(text, not) {
			t.Errorf("lists %q", not)
		}
	}
	if res, _ := hear(t, server, http.MethodGet, inboxList("prepare/none"), ""); res.StatusCode != 404 {
		t.Errorf("unknown folder: %d", res.StatusCode)
	}
}

// threeChapters gives "a.m4b" two chapters and each other file one.
type threeChapters struct{}

func (threeChapters) Chapters(_ context.Context, file string) ([]model.Chapter, error) {
	if filepath.Base(file) == "a.m4b" {
		return []model.Chapter{{Title: "Fog"}, {Start: 30 * time.Second, Title: "Sea"}}, nil
	}
	return []model.Chapter{{Title: "Gull"}}, nil
}

const hearShelf = "Novels"

// chapterSite is a library with a book of two files of 40 seconds.
func chapterSite(t *testing.T) (*httptest.Server, *sql.DB, string) {
	t.Helper()
	return chapterSiteWith(t, threeChapters{})
}

// chapterSiteWith is chapterSite with the chapters another reader tells.
func chapterSiteWith(t *testing.T, chapters books.ChapterReader) (*httptest.Server, *sql.DB, string) {
	t.Helper()
	d, folders := testkit.Database(t), testkit.Folders(t)
	dir := filepath.Join(folders[model.RootLibrary], "Ann/Fog")
	toneFile(t, filepath.Join(dir, "a.m4b"), "aac", "Fog", "1")
	toneFile(t, filepath.Join(dir, "b.m4b"), "aac", "Fog", "2")
	service := books.New([]books.Library{{Name: hearShelf, Folders: folders, Books: repos.NewBooks(d, hearShelf),
		Marks: repos.NewMark(d).Of(hearShelf), Paths: bookRules()}})
	service.UseChapters(chapters)
	service.UsePlayer(player(t))
	if _, err := service.Scan(context.Background(), hearShelf, func(look func() error) error { return look() }); err != nil {
		t.Fatal(err)
	}
	keep(t, bookFolders, d, map[string]files.Folders{hearShelf: folders})
	keep(t, bookServices, d, service)
	server := serve(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), testkit.Folders(t), rules(t)))
	return server, d, dir
}

func bookTone(file string) string {
	return "/ton/hoerbuch?" + url.Values{"bib": {hearShelf}, "ordner": {"Ann/Fog"}, "datei": {file}}.Encode()
}

// A chapter is a place in one of the files of its book.
func TestBookChapters(t *testing.T) {
	server, _, dir := chapterSite(t)
	has(t, server, "/hoerbuecher/Novels/buch/Ann/Fog", `data-load="/ton/hoerbuch/kapitel?bib=Novels&amp;ordner=Ann%2FFog"`, "Kapitel anhören")

	res, body := hear(t, server, http.MethodGet, "/ton/hoerbuch/kapitel?bib=Novels&ordner=Ann%2FFog", "")
	if res.StatusCode != 200 {
		t.Fatal(res.StatusCode, string(body))
	}
	inOrder(t, html.UnescapeString(string(body)), `data-cue="0.000" data-track="0"`, "Fog",
		`data-cue="30.000" data-track="0"`, "Sea", `data-cue="0.000" data-track="1"`, "Gull")

	res, _ = hear(t, server, http.MethodGet, bookTone("b.m4b"), "bytes=0-9")
	if res.StatusCode != 206 || res.Header.Get("Content-Type") != "audio/mp4" {
		t.Errorf("file: %d %s", res.StatusCode, res.Header.Get("Content-Type"))
	}
	if err := os.WriteFile(filepath.Join(dir, "new.m4b"), []byte("not in the catalogue"), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, path := range map[string]string{
		"not of the book": bookTone("new.m4b"),
		"dots":            bookTone("../Fog/a.m4b"),
		"unknown library": "/ton/hoerbuch?bib=x&ordner=Ann%2FFog&datei=a.m4b",
		"unknown book":    "/ton/hoerbuch?bib=Novels&ordner=Ann&datei=a.m4b",
	} {
		if res, body := hear(t, server, http.MethodGet, path, ""); res.StatusCode != 404 {
			t.Errorf("%s: %d %.80s", name, res.StatusCode, body)
		}
	}
}

// A waiting book is heard like one on the shelf.
func TestArrivalChapters(t *testing.T) {
	a := newArrivals(t)
	a.books.UsePlayer(player(t))
	folder := url.Values{"ordner": {fogArrival}}.Encode()
	a.page(t, arrivalAt("", fogArrival), "data-load=\"/ton/eingang/hoerbuch/kapitel?ordner=")

	res, body := hear(t, a.server, http.MethodGet, "/ton/eingang/hoerbuch/kapitel?"+folder, "")
	if res.StatusCode != 200 || !strings.Contains(string(body), `data-track="0"`) {
		t.Fatal(res.StatusCode, string(body))
	}
	tone := func(file string) int {
		res, _ := hear(t, a.server, http.MethodHead, "/ton/eingang/hoerbuch?"+folder+"&datei="+url.QueryEscape(file), "")
		return res.StatusCode
	}
	if got := tone("b.m4b"); got != 200 {
		t.Errorf("file: %d", got)
	}
	// Set aside, or no file of the book.
	for _, file := range []string{".rest/2.mp3", "._b.m4b", "../loose.m4b"} {
		if got := tone(file); got != 404 {
			t.Errorf("%s: %d", file, got)
		}
	}
	if err := os.Remove(filepath.Join(a.inbox, fogArrival, "b.m4b")); err != nil {
		t.Fatal(err)
	}
	if got := tone("b.m4b"); got != 404 {
		t.Errorf("gone: %d", got)
	}
}

// Each title of two albums that hold the same is in the queue twice, as one
// group, and a difference of loudness is told.
func TestTwiceHear(t *testing.T) {
	w := doubleAlbums(t)
	for file, gain := range map[string]string{"Bo/Sea/Tide.flac": "-6.00 dB", "Cy/Sea/Tide.mp3": "-9.20 dB"} {
		artist, _, _ := strings.Cut(file, "/")
		testkit.Audio(t, filepath.Join(w.dir, file), model.Tags{"ALBUM": {"Sea"}, "ALBUMARTIST": {artist}, "TITLE": {"Tide"}, "REPLAYGAIN_TRACK_GAIN": {gain}})
	}
	if _, err := w.lib.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := w.lib.PrintSound(context.Background()); err != nil {
		t.Fatal(err)
	}

	postLocation(t, w.server, "/wartung/doppelte/alben", nil)
	preview := html.UnescapeString(w.stage(t, albumcare.StagePlanned))
	inOrder(t, preview, "Titel vergleichen (2)", `data-queue="`, `"group":"0","version":"Geht"`, `"group":"0","version":"Bleibt"`,
		`"group":"1"`, "„Geht“ ist 3,2 dB lauter", `data-play="2"`, `data-play="3"`)
}

// A line of lyrics with a time is a button that plays from it.
func TestLyricsCues(t *testing.T) {
	server, dir := lyricsSite(t)
	if err := os.WriteFile(filepath.Join(dir, "Harbour.lrc"), []byte("[00:05.50]a\n[01:02]b\nplain\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// The album is read with its lyrics when it is scanned; the editor reads anew.
	body := page(t, server, "/liedtext/Ann/Sea?datei=Harbour.flac")
	inOrder(t, body, `data-queue="`, `data-draft="Ann/Sea/Harbour.flac"`, "data-settime", "<textarea")
	form := url.Values{"datei": {"Harbour.flac"}, "stand": {stampOf(t, body)}, "text": {"[00:05.50]a\r\n[01:02]b\r\nplain"}}
	_, preview := postBody(t, server, "/liedtext/Ann/Sea", form)
	inOrder(t, preview, `data-cue="5.500" data-track="0"`, `data-cue="62.000" data-track="0"`, "<p>", "plain")
}

// A FLAC named .mp3 is played as it is, with the type of its content (#288).
func TestMisnamedTone(t *testing.T) {
	d, folders := testkit.Database(t), testkit.Folders(t)
	dir := filepath.Join(folders[model.RootLibrary], "Ann/Sea")
	toneFile(t, filepath.Join(dir, "Harbour.flac"), "flac", "Harbour", "1")
	if err := os.Rename(filepath.Join(dir, "Harbour.flac"), filepath.Join(dir, "Harbour.mp3")); err != nil {
		t.Fatal(err)
	}
	lib := library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t))
	if _, err := lib.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	server, _ := serveInbox(t, d, lib, folders, nil)

	if queue := html.UnescapeString(page(t, server, "/album/Ann/Sea")); !strings.Contains(queue, `"converted":false`) {
		t.Error("the queue converts it")
	}
	res, body := hear(t, server, http.MethodGet, "/ton/musik?"+url.Values{"ordner": {"Ann/Sea"}, "datei": {"Harbour.mp3"}}.Encode(), "")
	if kind := res.Header.Get("Content-Type"); kind != "audio/flac" || !strings.HasPrefix(string(body), "fLaC") {
		t.Errorf("type %q, starts %q", kind, body[:min(4, len(body))])
	}
}

// Hidden files and what a link brings from elsewhere are not listed either.
func TestInboxListHidden(t *testing.T) {
	server, dir := hearInbox(t)
	hideTracks(t, dir)
	res, body := hear(t, server, http.MethodGet, "/ton/eingang/titel?"+url.Values{"ordner": {hearFolder}}.Encode(), "")
	for _, name := range []string{"._01", ".hid", ".kontor-x", "other.flac"} {
		if res.StatusCode != 200 || strings.Contains(string(body), name) {
			t.Errorf("listed: %s (%d)", name, res.StatusCode)
		}
	}
}

// Without any of its files a book has no chapters to hear.
func TestBookToneGone(t *testing.T) {
	server, _, dir := chapterSite(t)
	for _, name := range []string{"a.m4b", "b.m4b"} {
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	if res, body := hear(t, server, http.MethodGet, "/ton/hoerbuch/kapitel?bib=Novels&ordner=Ann%2FFog", ""); res.StatusCode != 404 {
		t.Errorf("%d %.120s", res.StatusCode, body)
	}
}
