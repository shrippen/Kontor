package library_test

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	imgpng "image/png"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"testing"

	"go.senan.xyz/taglib"

	"kontor/internal/files"
	"kontor/internal/model"
	"kontor/internal/paths"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/library"
	"kontor/internal/settings"
	"kontor/internal/testkit"
)

type world struct {
	folders files.Folders
	db      *sql.DB
	albums  *repos.Albums
	library *library.Service
	changes *change.Service // set by editable
}

func newWorld(t *testing.T) world {
	t.Helper()
	return worldWith(t, "$albumartist/[$year] $album/$title")
}

// worldWith is a world whose library has one path rule.
func worldWith(t *testing.T, rule string) world {
	t.Helper()
	d := testkit.Database(t)
	folders, albums := testkit.Folders(t), repos.NewAlbums(d)
	rules, err := paths.New(settings.Paths{Rules: []settings.PathRule{{Path: rule}}})
	if err != nil {
		t.Fatal(err)
	}
	return world{folders: folders, db: d, albums: albums, library: library.New(albums, repos.NewMark(d), folders, rules)}
}

func (w world) path(rel string) string { return filepath.Join(w.folders[model.RootLibrary], rel) }

func (w world) audio(t *testing.T, rel string, tags model.Tags) {
	t.Helper()
	testkit.Audio(t, w.path(rel), tags)
}

func (w world) scan(t *testing.T, want library.Result) {
	t.Helper()
	before := testkit.Tree(t, w.folders[model.RootLibrary])
	got, err := w.library.Scan(context.Background())
	if err != nil || got != want {
		t.Errorf("got %+v %v, want %+v", got, err, want)
	}
	if !maps.Equal(before, testkit.Tree(t, w.folders[model.RootLibrary])) {
		t.Error("the scan changed the library")
	}
}

func (w world) count(t *testing.T, table string) (n int) {
	t.Helper()
	if err := w.db.QueryRow("SELECT count(*) FROM " + table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestScanFollowsTheFiles(t *testing.T) {
	w := newWorld(t)
	w.audio(t, "A/One/1.flac", model.Tags{"ALBUM": {"One"}, "ALBUMARTIST": {"A"}})
	w.audio(t, "A/One/2.flac", model.Tags{"ALBUM": {"One"}})
	w.audio(t, "B/Two/1.mp3", model.Tags{"ALBUM": {"Two"}})
	w.audio(t, ".trash/Old/1.mp3", model.Tags{"ALBUM": {"Old"}})
	if err := os.WriteFile(w.path("A/artist.jpg"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	w.scan(t, library.Result{Albums: 2, Read: 2})
	w.scan(t, library.Result{Albums: 2})

	// A new cover, a changed tag (FLAC keeps its size), a folder gone.
	if err := os.WriteFile(w.path("A/One/cover.jpg"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	w.scan(t, library.Result{Albums: 2, Read: 1})
	w.audio(t, "A/One/1.flac", model.Tags{"ALBUM": {"Uno"}, "ALBUMARTIST": {"A"}})
	if err := os.RemoveAll(w.path("B")); err != nil {
		t.Fatal(err)
	}
	w.scan(t, library.Result{Albums: 1, Read: 1, Gone: 1})

	album, err := w.albums.Get("A/One")
	if err != nil || album.Title != "Uno" || album.Tracks != 2 || album.Cover != model.CoverFile {
		t.Errorf("%+v %v", album, err)
	}
	if files, tracks, tags := w.count(t, "files"), w.count(t, "tracks"), w.count(t, "track_tags"); files != 3 || tracks != 2 || tags != 2 {
		t.Errorf("left over: %d files, %d tracks, %d tags", files, tracks, tags)
	}
}

// One broken file must neither stop the scan nor vanish from it.
func TestScanKeepsBrokenFiles(t *testing.T) {
	w := newWorld(t)
	w.audio(t, "A/One/1.flac", model.Tags{"ALBUM": {"One"}})
	if err := os.WriteFile(w.path("A/One/2.flac"), []byte("not music"), 0o644); err != nil {
		t.Fatal(err)
	}
	w.scan(t, library.Result{Albums: 1, Read: 1})
	if album, err := w.albums.Get("A/One"); err != nil || album.Tracks != 2 || album.Problems != 1 || album.Title != "One" {
		t.Errorf("%+v %v", album, err)
	}
}

// The network was away for a moment: the next scan must look again, although
// size and date of the file are the same. Zeros in place of the file stand
// for the read that failed; root reads locked files, so rights would not do.
func TestScanTriesAgain(t *testing.T) {
	w := newWorld(t)
	path := w.path("A/One/1.flac")
	w.audio(t, "A/One/1.flac", model.Tags{"ALBUM": {"One"}})
	good, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	put := func(data []byte) {
		t.Helper()
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
			t.Fatal(err)
		}
	}

	put(make([]byte, len(good)))
	w.scan(t, library.Result{Albums: 1, Read: 1})
	put(good)
	w.scan(t, library.Result{Albums: 1, Read: 1})
	if album, err := w.albums.Get("A/One"); err != nil || album.Problems != 0 || album.Title != "One" {
		t.Errorf("%+v %v", album, err)
	}
}

func TestScanStops(t *testing.T) {
	w := newWorld(t)
	for i := range 30 {
		w.audio(t, fmt.Sprintf("A/%d/1.opus", i), model.Tags{"ALBUM": {"x"}})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := w.library.Scan(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("got %v", err)
	}
	w.scan(t, library.Result{Albums: 30, Read: 30})
}

// An empty library is a disk that is not there, not a collection sold.
func TestScanRefusesEmptyLibrary(t *testing.T) {
	w := newWorld(t)
	w.audio(t, "A/One/1.flac", model.Tags{"ALBUM": {"One"}})
	w.scan(t, library.Result{Albums: 1, Read: 1})
	if err := os.RemoveAll(w.path("A")); err != nil {
		t.Fatal(err)
	}
	if _, err := w.library.Scan(context.Background()); !errors.Is(err, library.ErrEmpty) {
		t.Errorf("got %v", err)
	}
	if w.count(t, "albums") != 1 {
		t.Error("the catalogue is gone")
	}
}

func beetsFile(t *testing.T) string {
	t.Helper()
	return beetsWith(t, `
INSERT INTO albums VALUES (1, 1771065473.07, 'A', 'One', 2001, 'ID-1'), (2, 1771065999, 'C', 'Three', 2003, NULL), (3, 1771065999, 'D', 'Four', 2004, NULL), (4, 1771065999, '', 'Two', 0, NULL);
INSERT INTO items VALUES (1, cast('A/One/1.flac' AS BLOB), 1), (2, cast('A/One/2.flac' AS BLOB), 1), (3, cast('C/Three/1.mp3' AS BLOB), 2), (4, cast('/inbox/auto/1/1.mp3' AS BLOB), 3), (5, cast('b/TWO/1.mp3' AS BLOB), 4);
INSERT INTO album_attributes VALUES (2, 'data_source', 'Discogs');
INSERT INTO item_attributes VALUES (1, 'data_source', 'MusicBrainz'), (2, 'lyrics_instrumental', '1'), (3, 'lyrics_instrumental', '0');`)
}

// beetsWith makes a library.db of beets with rows.
func beetsWith(t *testing.T, rows string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "library.db")
	d, err := sql.Open("sqlite3", "file:"+file)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	_, err = d.Exec(`
CREATE TABLE albums (id INTEGER PRIMARY KEY, added REAL, albumartist TEXT, album TEXT, year INTEGER, mb_albumid TEXT);
CREATE TABLE items (id INTEGER PRIMARY KEY, path BLOB, album_id INTEGER);
CREATE TABLE album_attributes (entity_id INTEGER, key TEXT, value TEXT);
CREATE TABLE item_attributes (entity_id INTEGER, key TEXT, value TEXT);` + rows)
	if err != nil {
		t.Fatal(err)
	}
	return file
}

func TestFromBeets(t *testing.T) {
	w := newWorld(t)
	if _, err := w.library.FromBeets(beetsFile(t)); !errors.Is(err, library.ErrNoScan) {
		t.Errorf("before a scan: %v", err)
	}
	w.audio(t, "A/One/1.flac", model.Tags{"ALBUM": {"One"}, "ALBUMARTIST": {"A"}, "DATE": {"2002"}, "MUSICBRAINZ_ALBUMID": {"id-1"}})
	w.audio(t, "B/Two/1.mp3", model.Tags{"ALBUM": {"Two"}})
	w.scan(t, library.Result{Albums: 2, Read: 2})

	file := beetsFile(t)
	got, err := w.library.FromBeets(file)
	if err != nil {
		t.Fatal(err)
	}
	want := []library.Difference{
		{Folder: "A/One", What: "tracks", Beets: "2", Kontor: "1"},
		{Folder: "A/One", What: "year", Beets: "2001", Kontor: "2002"},
		{Folder: "C/Three", What: "only in beets"},
		{Folder: "/inbox/auto/1", What: "outside the library"},
		{Folder: "B/Two", What: "folder", Beets: "b/TWO", Kontor: "B/Two"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %+v", got)
	}

	var added int64
	var source, instrumental string
	if err := w.db.QueryRow(`SELECT added, source, (SELECT group_concat(folder || '/' || name) FROM track_notes)
		FROM album_notes WHERE folder = 'A/One'`).Scan(&added, &source, &instrumental); err != nil {
		t.Fatal(err)
	}
	if added != 1771065473 || source != "MusicBrainz" || instrumental != "A/One/2.flac" {
		t.Errorf("%d %s %s", added, source, instrumental)
	}
	// Twice is as good as once.
	if _, err := w.library.FromBeets(file); err != nil || w.count(t, "album_notes") != 3 {
		t.Errorf("second run: %v", err)
	}
}

// An album in two folders gives each its notes; two albums in one folder
// are reported, and the first keeps its date.
func TestFromBeetsFolders(t *testing.T) {
	w := newWorld(t)
	for _, rel := range []string{"S/CD1/1.flac", "S/CD1/2.flac", "S/CD2/1.flac", "S/CD2/2.flac", "Q/Both/1.flac", "Q/Both/2.flac"} {
		w.audio(t, rel, model.Tags{"ALBUM": {path.Dir(rel)}})
	}
	w.scan(t, library.Result{Albums: 3, Read: 3})

	file := beetsWith(t, `
INSERT INTO albums VALUES (1, 100, '', 'S/CD1', 0, NULL), (2, 200, '', 'Q/Both', 0, NULL), (3, 300, '', 'Q/Both', 0, NULL);
INSERT INTO items VALUES (1, cast('S/CD1/1.flac' AS BLOB), 1), (2, cast('S/CD1/2.flac' AS BLOB), 1),
  (3, cast('S/CD2/1.flac' AS BLOB), 1), (4, cast('S/CD2/2.flac' AS BLOB), 1),
  (5, cast('Q/Both/1.flac' AS BLOB), 2), (6, cast('Q/Both/2.flac' AS BLOB), 3);
INSERT INTO item_attributes VALUES (4, 'lyrics_instrumental', '1');`)
	got, err := w.library.FromBeets(file)
	if err != nil {
		t.Fatal(err)
	}
	want := []library.Difference{
		{Folder: "S/CD2", What: "title", Beets: "S/CD1", Kontor: "S/CD2"},
		{Folder: "Q/Both", What: "tracks", Beets: "1", Kontor: "2"},
		{Folder: "Q/Both", What: "several albums in beets"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %+v", got)
	}

	var notes, added int64
	var instrumental string
	if err := w.db.QueryRow(`SELECT (SELECT count(*) FROM album_notes), (SELECT added FROM album_notes WHERE folder = 'Q/Both'),
		(SELECT group_concat(folder || '/' || name) FROM track_notes)`).Scan(&notes, &added, &instrumental); err != nil {
		t.Fatal(err)
	}
	if notes != 3 || added != 200 || instrumental != "S/CD2/2.flac" {
		t.Errorf("notes %d, added %d, instrumental %s", notes, added, instrumental)
	}
}

// A track added later to the first folder of an album keeps its mark.
func TestFromBeetsAlternating(t *testing.T) {
	w := newWorld(t)
	for _, rel := range []string{"S/CD1/1.flac", "S/CD1/2.flac", "S/CD2/1.flac", "T/a.flac", "T/b/1.flac", "T/c.flac"} {
		w.audio(t, rel, model.Tags{"ALBUM": {rel[:1]}})
	}
	w.scan(t, library.Result{Albums: 4, Read: 4})

	// T/b sorts between T/a and T/c: a folder inside the album's folder.
	got, err := w.library.FromBeets(beetsWith(t, `
INSERT INTO albums VALUES (1, 100, '', 'S', 0, NULL), (2, 100, '', 'T', 0, NULL);
INSERT INTO items VALUES (1, cast('S/CD1/1.flac' AS BLOB), 1), (2, cast('S/CD2/1.flac' AS BLOB), 1), (3, cast('S/CD1/2.flac' AS BLOB), 1),
  (4, cast('T/a.flac' AS BLOB), 2), (5, cast('T/b/1.flac' AS BLOB), 2), (6, cast('T/c.flac' AS BLOB), 2);
INSERT INTO item_attributes VALUES (3, 'lyrics_instrumental', '1'), (6, 'lyrics_instrumental', '1');`))
	if err != nil || len(got) != 0 {
		t.Errorf("differences %+v %v", got, err)
	}
	var instrumental string
	if err := w.db.QueryRow("SELECT coalesce(group_concat(folder || '/' || name ORDER BY folder), '') FROM track_notes").Scan(&instrumental); err != nil || instrumental != "S/CD1/2.flac,T/c.flac" {
		t.Errorf("instrumental %q %v", instrumental, err)
	}
}

// A library Kontor has marked is read only while it carries the mark: a
// disk with other music in its place leaves the catalogue alone.
func TestScanChecksMark(t *testing.T) {
	w := newWorld(t)
	w.audio(t, "A/One/1.flac", model.Tags{"ALBUM": {"One"}})
	w.scan(t, library.Result{Albums: 1, Read: 1})
	if err := repos.NewMark(w.db).Set("abc"); err != nil {
		t.Fatal(err)
	}
	w.audio(t, "B/Two/1.flac", model.Tags{"ALBUM": {"Two"}})

	if _, err := w.library.Scan(context.Background()); !errors.Is(err, library.ErrNotLibrary) {
		t.Errorf("without the mark: %v", err)
	}
	if n := w.count(t, "albums"); n != 1 {
		t.Errorf("%d albums after a refused scan", n)
	}

	if err := os.WriteFile(w.path(".kontor-library"), []byte("abc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	w.scan(t, library.Result{Albums: 2, Read: 1})
}

// A fresh catalogue on a marked library takes the mark over, so the
// next scan is guarded too (no change needed, and so read-only as well).
func TestScanTakesMark(t *testing.T) {
	w := newWorld(t)
	if err := os.WriteFile(w.path(".kontor-library"), []byte("abc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	w.audio(t, "A/One/1.flac", model.Tags{"ALBUM": {"One"}})
	w.scan(t, library.Result{Albums: 1, Read: 1})
	if mark, err := repos.NewMark(w.db).Get(); err != nil || mark != "abc" {
		t.Errorf("mark %q %v", mark, err)
	}
}

// png returns a picture of one colour, wider than high.
func png(t *testing.T, c color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 300, 200))
	draw.Draw(img, img.Bounds(), &image.Uniform{C: c}, image.Point{}, draw.Src)
	var out bytes.Buffer
	if err := imgpng.Encode(&out, img); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func (w world) color(t *testing.T, folder string) string {
	t.Helper()
	var c string
	err := w.db.QueryRow("SELECT color FROM covers WHERE folder = ?", folder).Scan(&c)
	if errors.Is(err, sql.ErrNoRows) {
		return "unread"
	}
	if err != nil {
		t.Fatal(err)
	}
	if c == "" {
		return "none"
	}
	return c
}

func TestScanReadsCovers(t *testing.T) {
	w := newWorld(t)
	red, blue := color.RGBA{R: 200, G: 30, B: 20, A: 255}, color.RGBA{R: 20, G: 40, B: 160, A: 255}

	w.audio(t, "A/File/1.flac", model.Tags{"ALBUM": {"File"}})
	if err := os.WriteFile(w.path("A/File/cover.png"), png(t, red), 0o644); err != nil {
		t.Fatal(err)
	}
	w.audio(t, "A/Inside/1.flac", model.Tags{"ALBUM": {"Inside"}})
	if err := taglib.WriteImage(w.path("A/Inside/1.flac"), png(t, blue)); err != nil {
		t.Fatal(err)
	}
	w.audio(t, "A/Bare/1.flac", model.Tags{"ALBUM": {"Bare"}})

	w.scan(t, library.Result{Albums: 3, Read: 3})
	for folder, want := range map[string]string{"A/File": "#c81e14", "A/Inside": "#1428a0", "A/Bare": "none"} {
		if got := w.color(t, folder); got != want {
			t.Errorf("%s: colour %s, want %s", folder, got, want)
		}
	}
}

// After migration 0003 no album has a cover row and its new counts are 0:
// the next scan reads every album again, those without a cover too.
func TestScanAfterShelfMigration(t *testing.T) {
	w := newWorld(t)
	w.audio(t, "A/Bare/1.flac", model.Tags{"ALBUM": {"Bare"}, "LYRICS": {"[00:01.00]la"}})
	w.scan(t, library.Result{Albums: 1, Read: 1})
	if _, err := w.db.Exec("DELETE FROM covers; UPDATE albums SET synced = 0"); err != nil {
		t.Fatal(err)
	}

	w.scan(t, library.Result{Albums: 1, Read: 1})
	if album, err := w.albums.Get("A/Bare"); err != nil || album.Synced != 1 {
		t.Errorf("synced %+v %v", album.Synced, err)
	}
}

// An m4b beside other music was no track before Kontor read m4b. Migration
// 0031 takes the time of such a file away: the next scan reads its folder.
func TestScanBeforeM4B(t *testing.T) {
	w := newWorld(t)
	w.audio(t, "A/Mixed/1.mp3", model.Tags{"ALBUM": {"Mixed"}})
	w.audio(t, "A/Mixed/2.m4b", model.Tags{"ALBUM": {"Mixed"}})
	w.audio(t, "A/Other/1.mp3", model.Tags{"ALBUM": {"Other"}})
	w.scan(t, library.Result{Albums: 2, Read: 2})
	if _, err := w.db.Exec("DELETE FROM tracks WHERE name = '2.m4b'; UPDATE files SET changed = 0 WHERE name LIKE '%.m4b'"); err != nil {
		t.Fatal(err)
	}

	w.scan(t, library.Result{Albums: 2, Read: 1})
	if entry, err := w.library.Album("A/Mixed"); err != nil || len(entry.Tracks) != 2 {
		t.Errorf("%d tracks, %v", len(entry.Tracks), err)
	}
}

// After a scan the page proposes what the albums need: here a folder the
// rules spell with other capitals, and one the rules want elsewhere.
func TestHints(t *testing.T) {
	w := newWorld(t)
	tags := func(artist, album string) model.Tags {
		return model.Tags{"ALBUMARTIST": {artist}, "ALBUM": {album}, "DATE": {"2001"}, "TITLE": {"Song"},
			"MUSICBRAINZ_ALBUMID": {"x"}}
	}
	w.audio(t, "Ann/[2001] One/1.flac", tags("Ann", "One"))
	w.audio(t, "ann/[2001] Two/1.flac", tags("Ann", "Two"))
	w.audio(t, "Ann/Three/1.flac", tags("Ann", "Three"))
	w.scan(t, library.Result{Albums: 3, Read: 3})

	hints, err := w.library.Hints()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, h := range hints {
		if h.Kind == model.HintCase || h.Kind == model.HintFolder {
			got[h.Card.Folder] = string(h.Kind) + " " + h.Want
		}
	}
	want := map[string]string{"ann/[2001] Two": "case Ann/[2001] Two", "Ann/Three": "folder Ann/[2001] Three"}
	if !maps.Equal(got, want) {
		t.Errorf("folder hints %v, want %v", got, want)
	}
}

// Two editions beets keeps apart (%aunique) want the same folder by the
// rules here: neither is proposed to move onto the other. An album whose
// tags make no path is named as such.
func TestHintsClashAndNoPath(t *testing.T) {
	w := newWorld(t)
	tags := model.Tags{"ALBUMARTIST": {"Ann"}, "ALBUM": {"One"}, "DATE": {"2001"}, "TITLE": {"Song"}, "MUSICBRAINZ_ALBUMID": {"x"}}
	w.audio(t, "Ann/[2001] One/1.flac", tags)
	w.audio(t, "Ann/[2001] One [2]/1.flac", tags)
	w.audio(t, "Bo/Two/1.flac", model.Tags{"ARTIST": {"Bo"}, "ALBUM": {"Two"}, "DATE": {"2001"}, "MUSICBRAINZ_ALBUMID": {"y"}})
	w.scan(t, library.Result{Albums: 3, Read: 3})

	hints, err := w.library.Hints()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]model.HintKind{}
	for _, h := range hints {
		if h.Kind == model.HintCase || h.Kind == model.HintFolder || h.Kind == model.HintNoPath {
			got[h.Card.Folder] = h.Kind
		}
	}
	if want := map[string]model.HintKind{"Bo/Two": model.HintNoPath}; !maps.Equal(got, want) {
		t.Errorf("hints %v, want %v", got, want)
	}
}

// The proposals are worked out once for each state of the database: the page of
// the maintenance and the number in the menu ask for the same ones.
func TestHintsKept(t *testing.T) {
	w := newWorld(t)
	beat := int64(1)
	w.library.UseBeat(func() (int64, error) { return beat, nil })
	count := func() int {
		hints, err := w.library.Hints()
		if err != nil {
			t.Fatal(err)
		}
		return len(hints)
	}
	if got := count(); got != 0 {
		t.Fatalf("%d hints for no album", got)
	}

	w.audio(t, "Ann/Three/1.flac", model.Tags{"ALBUMARTIST": {"Ann"}, "ALBUM": {"Three"}, "DATE": {"2001"}, "TITLE": {"Song"}})
	w.scan(t, library.Result{Albums: 1, Read: 1})
	if got := count(); got != 0 {
		t.Errorf("worked out anew without another beat: %d", got)
	}
	beat++
	if count() == 0 {
		t.Error("the new album is not told after another beat")
	}
}

// Tags that make a nameless folder ("..") are no reason to fail the scan,
// and a folder whose album cannot be read is still taken.
func TestHintsNamelessAndUnreadable(t *testing.T) {
	w := newWorld(t)
	w.audio(t, "Odd/1.flac", model.Tags{"ALBUMARTIST": {".."}, "ALBUM": {"One"}, "DATE": {"2001"}, "TITLE": {"Song"}})
	w.audio(t, "Ann/One/1.flac", model.Tags{"ALBUMARTIST": {"Ann"}, "ALBUM": {"One"}, "DATE": {"2001"}, "TITLE": {"Song"}})
	if err := os.MkdirAll(w.path("Ann/[2001] One"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(w.path("Ann/[2001] One/1.flac"), []byte("not flac"), 0o644); err != nil {
		t.Fatal(err)
	}
	w.scan(t, library.Result{Albums: 3, Read: 3})

	hints, err := w.library.Hints()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]model.HintKind{}
	for _, h := range hints {
		if h.Kind == model.HintCase || h.Kind == model.HintFolder || h.Kind == model.HintNoPath {
			got[h.Card.Folder] = h.Kind
		}
	}
	if want := map[string]model.HintKind{"Odd": model.HintNoPath}; !maps.Equal(got, want) {
		t.Errorf("hints %v, want %v", got, want)
	}
}

// Pages read how far a scan is while it runs, and how the last one ended.
func TestProgress(t *testing.T) {
	w := newWorld(t)
	if p := w.library.Progress(); p.Running || !p.Ended.IsZero() {
		t.Errorf("before any scan: %+v", p)
	}
	for i := range 3 {
		w.audio(t, fmt.Sprintf("A/%d/1.flac", i), model.Tags{"ALBUM": {"x"}})
	}

	// The scan runs beside; this side reads its progress until it ends.
	scanned := make(chan error, 1)
	go func() {
		_, err := w.library.Scan(context.Background())
		scanned <- err
	}()
	for p := w.library.Progress(); p.Ended.IsZero(); p = w.library.Progress() {
		if p.Read > p.Total {
			t.Errorf("read %d of %d", p.Read, p.Total)
		}
	}
	if err := <-scanned; err != nil {
		t.Fatal(err)
	}

	p := w.library.Progress()
	if p.Running || p.Read != 3 || p.Total != 3 || p.Ended.IsZero() || p.Result.Albums != 3 || p.Err != "" {
		t.Errorf("after a scan: %+v", p)
	}
}

// A failed scan leaves its reason for the pages.
func TestProgressAfterFailure(t *testing.T) {
	w := newWorld(t)
	w.audio(t, "A/One/1.flac", model.Tags{"ALBUM": {"One"}})
	w.scan(t, library.Result{Albums: 1, Read: 1})
	if err := os.RemoveAll(w.path("A")); err != nil {
		t.Fatal(err)
	}
	if _, err := w.library.Scan(context.Background()); !errors.Is(err, library.ErrEmpty) {
		t.Fatal(err)
	}
	if p := w.library.Progress(); p.Running || p.Err != library.ErrEmpty.Error() {
		t.Errorf("after a failed scan: %+v", p)
	}
}

// Midway through a scan the album may already lie where the old proposal
// wanted it: the page proposes no move onto a folder in the catalogue.
func TestHintsMidScan(t *testing.T) {
	w := newWorld(t)
	w.audio(t, "Ann/Three/1.flac", model.Tags{"ALBUMARTIST": {"Ann"}, "ALBUM": {"Three"}, "DATE": {"2001"}, "TITLE": {"Song"}})
	w.scan(t, library.Result{Albums: 1, Read: 1})

	// What a scan stores first when the owner moved the folder outside.
	if err := w.albums.Put([]model.Entry{{Album: model.Album{Folder: "Ann/[2001] Three"}}}); err != nil {
		t.Fatal(err)
	}
	hints, err := w.library.Hints()
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range hints {
		if h.Kind == model.HintFolder || h.Kind == model.HintCase {
			t.Errorf("%s: move to %s, where an album is", h.Card.Folder, h.Want)
		}
	}
}

// Two editions beets keeps apart with %aunique are told apart here too:
// the one beets put in "One [2005]" stays, the other is told where.
func TestHintsAunique(t *testing.T) {
	w := worldWith(t, "$albumartist/$album%aunique{}/$title")
	edition := func(year string) model.Tags {
		return model.Tags{"ALBUMARTIST": {"Ann"}, "ALBUM": {"One"}, "DATE": {year}, "TITLE": {"Song"}, "MUSICBRAINZ_ALBUMID": {"id" + year}}
	}
	w.audio(t, "Ann/One [2005]/1.flac", edition("2005"))
	w.audio(t, "Ann/One/1.flac", edition("2001"))
	w.scan(t, library.Result{Albums: 2, Read: 2})

	hints, err := w.library.Hints()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, h := range hints {
		if h.Kind == model.HintFolder {
			got[h.Card.Folder] = h.Want
		}
	}
	if want := map[string]string{"Ann/One": "Ann/One [2001]"}; !maps.Equal(got, want) {
		t.Errorf("hints %v, want %v", got, want)
	}
}

// An album that left the catalogue although its files are there, as after a
// change that read it half, comes back with the next scan.
func TestScanBringsBackDropped(t *testing.T) {
	w := newWorld(t)
	w.audio(t, "A/One/1.flac", model.Tags{"ALBUM": {"One"}})
	w.scan(t, library.Result{Albums: 1, Read: 1})
	if err := w.albums.Drop([]string{"A/One"}); err != nil {
		t.Fatal(err)
	}

	w.scan(t, library.Result{Albums: 1, Read: 1})
	if album, err := w.albums.Get("A/One"); err != nil || album.Tracks != 1 {
		t.Errorf("%+v %v", album, err)
	}
}

// beets may write an umlaut as one sign where the disk has two, as after a copy
// from macOS: it is one album, under the name of the disk.
func TestFromBeetsUmlaut(t *testing.T) {
	const mac, typed = "Bjo\u0308rk/Fog", "Bj\u00f6rk/Fog"
	w := newWorld(t)
	w.audio(t, mac+"/1.flac", model.Tags{"ALBUM": {"Fog"}})
	w.audio(t, "Mo\u0308we/Sea/1.flac", model.Tags{"ALBUM": {"Sea"}})
	w.scan(t, library.Result{Albums: 2, Read: 2})

	got, err := w.library.FromBeets(beetsWith(t, `
INSERT INTO albums VALUES (1, 100, '', 'Fog', 0, NULL), (2, 100, '', 'Sea', 0, NULL);
INSERT INTO items VALUES (1, cast('`+typed+`/1.flac' AS BLOB), 1), (2, cast('M`+"\u00d6"+`WE/Sea/1.flac' AS BLOB), 2);`))
	if err != nil {
		t.Fatal(err)
	}
	// Only the capitals are a difference.
	want := []library.Difference{{Folder: "Mo\u0308we/Sea", What: "folder", Beets: "M\u00d6WE/Sea", Kontor: "Mo\u0308we/Sea"}}
	if !slices.Equal(got, want) {
		t.Errorf("got %+q", got)
	}
	var folders string
	if err := w.db.QueryRow("SELECT group_concat(folder, ';' ORDER BY folder) FROM album_notes").Scan(&folders); err != nil || folders != mac+";Mo\u0308we/Sea" {
		t.Errorf("notes of %+q, %v", folders, err)
	}
}
