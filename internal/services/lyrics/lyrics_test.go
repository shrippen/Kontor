package lyrics_test

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"kontor/internal/files"
	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/paths"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
	"kontor/internal/services/lyrics"
	"kontor/internal/settings"
	"kontor/internal/testkit"
)

const album = "Ann/Sea"

// sources say for each title what they have; a sure text names the album and
// length asked for.
type sources struct {
	texts  map[string]string
	unsure map[string]bool
	asked  []string
	down   []model.LyricSource
	mu     sync.Mutex // guards asked
	hold   string     // a title whose first question waits for release
	held   chan struct{}
	freed  chan struct{}
}

func (s *sources) Each(_ context.Context, q model.LyricQuery, see func(model.Lyric) bool) error {
	s.mu.Lock()
	s.asked = append(s.asked, q.Title)
	held := s.hold == q.Title
	if held {
		s.hold = ""
	}
	s.mu.Unlock()
	if held {
		close(s.held)
		<-s.freed
	}
	found := model.Lyric{Source: model.SourceLRCLIB, Text: s.texts[q.Title], Album: q.Album, Length: q.Length}
	if s.unsure[q.Title] {
		found = model.Lyric{Source: model.SourceGenius, Text: s.texts[q.Title]}
	}
	if found.Text != "" {
		see(found)
	}
	return nil
}

func (s *sources) Down() []model.LyricSource { return s.down }

type world struct {
	t       *testing.T
	folders files.Folders
	db      *sql.DB
	albums  *repos.Albums
	library *library.Service
	changes *change.Service
	queue   *jobs.Queue
	sweeps  *jobs.Queue
	songs   *sources
	words   *lyrics.Service
}

// newWorld is a library with an album of the tracks "one", "two" and "three",
// and these files beside them.
func newWorld(t *testing.T, sides map[string]string) *world {
	t.Helper()
	d, folders := testkit.Database(t), testkit.Folders(t)
	w := &world{t: t, folders: folders, db: d, albums: repos.NewAlbums(d), queue: jobs.New(), sweeps: jobs.New(),
		songs: &sources{texts: map[string]string{}, unsure: map[string]bool{}}}
	for i, title := range []string{"one", "two", "three"} {
		testkit.Audio(t, w.path(album+"/"+title+".flac"), model.Tags{"ALBUM": {"Sea"}, "ALBUMARTIST": {"Ann"},
			"ARTIST": {"Ann"}, "TITLE": {title}, "TRACKNUMBER": {string(rune('1' + i))}})
	}
	for name, content := range sides {
		w.put(name, content)
	}

	rules, err := paths.New(settings.Paths{Rules: []settings.PathRule{{Path: "$albumartist/$album/$title"}}})
	if err != nil {
		t.Fatal(err)
	}
	w.library = library.New(w.albums, repos.NewMark(d), folders, rules)
	w.scan()
	w.changes = change.New(repos.NewChanges(d), repos.NewMark(d), apply.New(folders, apply.Writable), folders)
	if err := (change.Libraries{model.MusicLibrary: w.changes}).Adopt(model.MusicLibrary); err != nil {
		t.Fatal(err)
	}
	w.words = w.service(lyrics.Writable)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	swept := make(chan struct{})
	go func() { defer close(done); w.queue.Serve(ctx) }()
	go func() { defer close(swept); w.sweeps.Serve(ctx) }()
	t.Cleanup(func() { cancel(); <-done; <-swept })
	return w
}

func (w *world) service(mode lyrics.Mode) *lyrics.Service { return w.with(mode, w.songs) }

// asking is the service with another source.
func (w *world) asking(songs lyrics.Songs) *lyrics.Service { return w.with(lyrics.Writable, songs) }

func (w *world) with(mode lyrics.Mode, songs lyrics.Songs) *lyrics.Service {
	return lyrics.New(lyrics.Parts{Albums: w.albums, Store: repos.NewLyrics(w.db), Changes: w.changes, Folders: w.folders,
		Queue: w.queue, Sweeps: w.sweeps, Songs: func() lyrics.Songs { return songs }, Mode: mode})
}

func (w *world) path(rel string) string { return filepath.Join(w.folders[model.RootLibrary], rel) }

func (w *world) put(name, content string) {
	w.t.Helper()
	if err := os.WriteFile(w.path(album+"/"+name), []byte(content), 0o644); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) scan() {
	w.t.Helper()
	if _, err := w.library.Scan(context.Background()); err != nil {
		w.t.Fatal(err)
	}
}

// files are those of the album but for the tracks, name → content.
func (w *world) files() map[string]string {
	w.t.Helper()
	entries, err := os.ReadDir(w.path(album))
	if err != nil {
		w.t.Fatal(err)
	}
	out := map[string]string{}
	for _, e := range entries {
		if filepath.Ext(e.Name()) == ".flac" {
			continue
		}
		data, err := os.ReadFile(w.path(album + "/" + e.Name()))
		if err != nil {
			w.t.Fatal(err)
		}
		out[e.Name()] = string(data)
	}
	return out
}

// done waits for the jobs and returns the page.
func (w *world) done() lyrics.Page {
	w.t.Helper()
	for range 1000 {
		page, err := w.words.Album(album)
		if err != nil {
			w.t.Fatal(err)
		}
		if !page.Waiting {
			return page
		}
		time.Sleep(5 * time.Millisecond)
	}
	w.t.Fatal("the jobs do not end")
	return lyrics.Page{}
}

func (w *world) search(name string) lyrics.Page {
	w.t.Helper()
	if err := w.words.AskSearch(album, name); err != nil {
		w.t.Fatal(err)
	}
	return w.done()
}

// yes ticks the finds of these tracks.
func yes(page lyrics.Page, names ...string) map[string]string {
	out := map[string]string{}
	for _, row := range page.Rows {
		if slices.Contains(names, row.Track.Name) && row.Found != nil {
			out[row.Track.Name] = row.Found.Stamp
		}
	}
	return out
}

func (w *world) undo(id int64) {
	w.t.Helper()
	if _, err := w.changes.Undo(id); err != nil {
		w.t.Fatal(err)
	}
}

// A search writes nothing. The ticked texts land beside their tracks, one with
// times of words as .elrc, never in the tag; undo takes them away.
func TestSearchAndWrite(t *testing.T) {
	w := newWorld(t, nil)
	w.songs.texts = map[string]string{"one": "[00:00.10]a", "two": "[00:00.10]<00:00.20>b"}
	w.songs.unsure["two"] = true

	page := w.search("")
	if len(w.files()) != 0 {
		t.Fatalf("a search wrote %v", w.files())
	}
	rows := map[string]lyrics.Row{}
	for _, row := range page.Rows {
		rows[row.Track.Name] = row
	}
	if !rows["one.flac"].Found.Sure || rows["two.flac"].Found.Sure || rows["two.flac"].Found.Ext != ".elrc" || rows["three.flac"].Found.Lyric.Text != "" {
		t.Errorf("%+v %+v %+v", rows["one.flac"].Found, rows["two.flac"].Found, rows["three.flac"].Found)
	}

	before := testkit.Tree(t, w.folders[model.RootLibrary])
	if err := w.words.AskWrite(album, yes(page, "one.flac", "two.flac")); err != nil {
		t.Fatal(err)
	}
	page = w.done()
	if want := map[string]string{"one.lrc": "[00:00.10]a", "two.elrc": "[00:00.10]<00:00.20>b"}; !maps.Equal(w.files(), want) || page.Failed != nil {
		t.Fatalf("%v %v", w.files(), page.Failed)
	}
	if page.Written == 0 || page.Rows[0].Side == "" {
		t.Errorf("page: %+v", page)
	}

	w.undo(page.Written)
	if got := testkit.Tree(t, w.folders[model.RootLibrary]); !maps.Equal(got, before) {
		t.Errorf("after undo: %v", got)
	}
}

// Beside a file of lyrics of any kind, and on a marked track, nothing is
// searched or written (A-15, Y-04).
func TestSearchLeaves(t *testing.T) {
	w := newWorld(t, map[string]string{"one.srt": "1\n00:00:01,000 --> 00:00:02,000\nx\n"})
	if err := w.words.Mark(album, "two.flac", model.Instrumental); err != nil {
		t.Fatal(err)
	}
	w.songs.texts = map[string]string{"one": "a", "two": "b", "three": "c"}
	w.search("")
	w.search("one.flac")
	w.search("two.flac")
	if want := []string{"three"}; !slices.Equal(w.songs.asked, want) {
		t.Errorf("asked %v, want %v", w.songs.asked, want)
	}
	if err := w.words.AskSearch(album, "nine.flac"); !errors.Is(err, lyrics.ErrNoTrack) {
		t.Errorf("an unknown track: %v", err)
	}
}

// A file that came since the search is not overwritten, and a text the page did
// not show is not written.
func TestWriteStale(t *testing.T) {
	w := newWorld(t, nil)
	w.songs.texts = map[string]string{"one": "a", "two": "b"}
	page := w.search("")

	w.put("one.txt", "mine")
	chosen := yes(page, "one.flac", "two.flac")
	chosen["two.flac"] = model.ContentSum("another")
	if err := w.words.AskWrite(album, chosen); err != nil {
		t.Fatal(err)
	}
	if page = w.done(); !errors.Is(page.Failed, lyrics.ErrStale) {
		t.Errorf("failed: %v", page.Failed)
	}
	if want := map[string]string{"one.txt": "mine"}; !maps.Equal(w.files(), want) {
		t.Errorf("%v", w.files())
	}
}

// The mark stays through a new read of the files, and can be taken back.
func TestMark(t *testing.T) {
	w := newWorld(t, nil)
	if err := w.words.Mark(album, "", model.Instrumental); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(w.path(album+"/one.flac"), later, later); err != nil {
		t.Fatal(err)
	}
	w.scan()

	words := func() model.Words {
		cards, err := w.albums.Cards()
		if err != nil || len(cards) != 1 {
			t.Fatal(cards, err)
		}
		if cards[0].Instrumental == 3 {
			return model.WordsInstrumental
		}
		return model.WordsMissing
	}
	if words() != model.WordsInstrumental || w.search("").Rows[0].Silent != true || len(w.songs.asked) != 0 {
		t.Error("the mark is lost")
	}
	if err := w.words.Mark(album, "", model.Sung); err != nil {
		t.Fatal(err)
	}
	if words() != model.WordsMissing {
		t.Error("the mark stays")
	}
}

func TestReadOnly(t *testing.T) {
	w := newWorld(t, map[string]string{"one.txt": "a"})
	only := w.service(lyrics.ReadOnly)
	for _, err := range []error{
		only.AskWrite(album, map[string]string{"one.flac": "x"}),
		only.AskSave(album, "one.flac", "x", "y"),
		only.Convert(album, "x", 0),
	} {
		if !errors.Is(err, lyrics.ErrReadOnly) {
			t.Errorf("%v", err)
		}
	}
}

// edit sends the editor of a track with a shift, then writes what the preview
// shows.
func (w *world) edit(name string, in lyrics.Input, text func(string) string) lyrics.Page {
	w.t.Helper()
	draft, err := w.words.Draft(album, name)
	if err != nil {
		w.t.Fatal(err)
	}
	in.Stamp, in.Text = draft.Stamp, text(draft.Text)
	checked, err := w.words.Check(album, name, in)
	if err != nil {
		w.t.Fatal(err)
	}
	if err := w.words.AskSave(album, name, draft.Stamp, checked.Result); err != nil {
		w.t.Fatal(err)
	}
	return w.done()
}

func same(text string) string { return text }

// Headers, times of words and the line endings stay; an .elrc is changed, the
// .lrc with less beside it is left alone (Y-05). Undo brings the very file.
func TestEdit(t *testing.T) {
	const elrc = "[ar:Ann]\r\n[00:05.00]<00:05.50>Fog\r\n[00:09.00]on\r\n"
	w := newWorld(t, map[string]string{"one.elrc": elrc, "one.lrc": "[00:05.00]Fog\n"})

	page := w.edit("one.flac", lyrics.Input{Shift: "-6"}, same)
	want := map[string]string{"one.elrc": "[ar:Ann]\r\n[00:00.00]<00:00.00>Fog\r\n[00:03.00]on\r\n", "one.lrc": "[00:05.00]Fog\n"}
	if !maps.Equal(w.files(), want) || page.Failed != nil {
		t.Fatalf("%q %v", w.files(), page.Failed)
	}
	w.undo(page.Written)
	if got := w.files()["one.elrc"]; got != elrc {
		t.Errorf("after undo %q", got)
	}
}

// A .txt becomes a .lrc and stays; the words of the tag or none a new file.
func TestEditNew(t *testing.T) {
	w := newWorld(t, map[string]string{"one.txt": "old"})
	w.edit("one.flac", lyrics.Input{}, func(s string) string { return s + " new" })
	w.edit("two.flac", lyrics.Input{}, func(string) string { return "[00:01.00]b" })
	want := map[string]string{"one.txt": "old", "one.lrc": "old new\n", "two.lrc": "[00:01.00]b\n"}
	if !maps.Equal(w.files(), want) {
		t.Errorf("%q", w.files())
	}
}

func TestCheck(t *testing.T) {
	w := newWorld(t, map[string]string{"one.lrc": "[00:05.00]a\n"})
	draft, err := w.words.Draft(album, "one.flac")
	if err != nil {
		t.Fatal(err)
	}
	check := func(in lyrics.Input) lyrics.Checked {
		t.Helper()
		in.Stamp = draft.Stamp
		out, err := w.words.Check(album, "one.flac", in)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}

	if got := check(lyrics.Input{Text: "[00:99.00]a"}); !got.Bad || len(got.Problems) != 1 {
		t.Errorf("unreadable: %+v", got)
	}
	if err := w.words.AskSave(album, "one.flac", draft.Stamp, "[00:99.00]a"); !errors.Is(err, lyrics.ErrBadTime) {
		t.Errorf("unreadable written: %v", err)
	}
	if err := w.words.AskSave(album, "one.flac", draft.Stamp, " \n"); !errors.Is(err, lyrics.ErrEmpty) {
		t.Errorf("empty written: %v", err)
	}
	if got := check(lyrics.Input{Text: "[00:05.00]a\n[00:01.00]b"}); got.Bad || len(got.Problems) != 1 {
		t.Errorf("order: %+v", got)
	}
	if got := check(lyrics.Input{Text: "a", Shift: "soon"}); !got.Wrong || got.Result != "a" {
		t.Errorf("shift: %+v", got)
	}
	if got := check(lyrics.Input{Text: "[00:05.00]a"}); !got.Same {
		t.Errorf("same: %+v", got)
	}

	w.put("one.lrc", "[00:05.00]changed\n")
	if err := w.words.AskSave(album, "one.flac", draft.Stamp, "[00:05.00]b"); err != nil {
		t.Fatal(err)
	}
	if page := w.done(); !errors.Is(page.Failed, lyrics.ErrStale) || w.files()["one.lrc"] != "[00:05.00]changed\n" {
		t.Errorf("changed since: %v", page.Failed)
	}
}

// A format Kontor cannot change is shown, but never written.
func TestCheckFixed(t *testing.T) {
	w := newWorld(t, map[string]string{"two.srt": "x"})
	srt, err := w.words.Draft(album, "two.flac")
	if err != nil || !srt.Fixed {
		t.Fatalf("%+v %v", srt, err)
	}
	if err := w.words.AskSave(album, "two.flac", srt.Stamp, "y"); !errors.Is(err, lyrics.ErrFixed) {
		t.Errorf("srt written: %v", err)
	}
}

// .txt that are the only words become .lrc in UTF-8, from whatever encoding,
// and only then go to the trash; hidden ones go too, others stay (Y-06).
func TestConvert(t *testing.T) {
	w := newWorld(t, map[string]string{
		"one.txt":   "M\xfcller", // Windows-1252
		"two.txt":   "\xff\xfea\x00b\x00",
		"two.srt":   "x",
		"notes.txt": "not lyrics",
	})
	before := testkit.Tree(t, w.folders[model.RootLibrary])
	plains, err := w.words.Plains(0)
	if err != nil || len(plains.Albums) != 1 {
		t.Fatalf("%+v %v", plains, err)
	}
	found := plains.Albums[0]
	if len(found.Convert) != 1 || found.Convert[0].Text != "Müller" || !slices.Equal(found.Spare, []string{"two.txt"}) {
		t.Fatalf("%+v", found)
	}

	if err := w.words.Convert(album, found.Stamp, 0); err != nil {
		t.Fatal(err)
	}
	page := w.done()
	want := map[string]string{"one.lrc": "Müller", "two.srt": "x", "notes.txt": "not lyrics"}
	if !maps.Equal(w.files(), want) {
		t.Fatalf("%q", w.files())
	}
	if plains, _ = w.words.Plains(0); plains.Total != 0 {
		t.Errorf("still proposed: %+v", plains)
	}
	w.undo(page.Written)
	if got := testkit.Tree(t, w.folders[model.RootLibrary]); !maps.Equal(got, before) {
		t.Errorf("after undo: %v", got)
	}
}

// A .txt whose letters are not for sure stays, and is not put away.
func TestConvertUnclear(t *testing.T) {
	const torn = "Gr\xc3\xbc\xc3\x9fe \xfc" // UTF-8 and Windows-1252 in one
	w := newWorld(t, map[string]string{"one.txt": torn, "two.txt": "b"})
	plains, err := w.words.Plains(0, album)
	if err != nil || len(plains.Albums) != 1 || plains.Albums[0].Convert[0].Clear {
		t.Fatalf("%+v %v", plains, err)
	}
	if err := w.words.Convert(album, plains.Albums[0].Stamp, 0); !errors.Is(err, lyrics.ErrUnclear) {
		t.Errorf("not told: %v", err)
	}
	if want := map[string]string{"one.txt": torn, "two.lrc": "b"}; !maps.Equal(w.files(), want) {
		t.Errorf("%q", w.files())
	}
}

// A .txt changed since the list was shown is left alone.
func TestConvertStale(t *testing.T) {
	w := newWorld(t, map[string]string{"one.txt": "a"})
	plains, err := w.words.Plains(0)
	if err != nil {
		t.Fatal(err)
	}
	w.put("one.txt", "another")
	err = w.words.Convert(album, plains.Albums[0].Stamp, 0)
	if want := map[string]string{"one.txt": "another"}; !maps.Equal(w.files(), want) || !errors.Is(err, lyrics.ErrStale) {
		t.Errorf("%q %v", w.files(), err)
	}
}

// A file whose letters are not known is not written over.
func TestEditUnclear(t *testing.T) {
	const torn = "Gr\xc3\xbc\xc3\x9fe \xfc"
	w := newWorld(t, map[string]string{"one.lrc": torn})
	draft, err := w.words.Draft(album, "one.flac")
	if err != nil || !draft.Fixed {
		t.Fatalf("%+v %v", draft, err)
	}
	if err := w.words.AskSave(album, "one.flac", draft.Stamp, "a"); !errors.Is(err, lyrics.ErrFixed) {
		t.Errorf("written: %v", err)
	}
}
