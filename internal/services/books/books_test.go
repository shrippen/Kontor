package books

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"kontor/internal/drivers/ffmpeg"
	"kontor/internal/files"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/repos"
	"kontor/internal/testkit"
)

const novels = "novels"

// told gives every file the same chapters and counts how often it is asked.
type told struct {
	chapters []model.Chapter
	err      error

	mu    sync.Mutex
	asked []string
}

func (c *told) Chapters(_ context.Context, file string) ([]model.Chapter, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.asked = append(c.asked, filepath.Base(file))
	return c.chapters, c.err
}

func libraryOn(d *sql.DB, name string, folders files.Folders) Library {
	return Library{Name: name, Folders: folders, Books: repos.NewBooks(d, name), Marks: repos.NewMark(d).Of(name)}
}

// fresh returns a service with one empty library and its folder.
func fresh(t *testing.T) (*Service, string) {
	t.Helper()
	folders := testkit.Folders(t)
	return New([]Library{libraryOn(testkit.Database(t), novels, folders)}), folders[model.RootLibrary]
}

func atOnce(look func() error) error { return look() }

func scanned(t *testing.T, s *Service, want Result) {
	t.Helper()
	got, err := s.Scan(context.Background(), novels, atOnce)
	if err != nil || got != want {
		t.Fatalf("scan: %+v, %v, want %+v", got, err, want)
	}
}

func book(t *testing.T, s *Service, folder string) model.BookEntry {
	t.Helper()
	found, err := s.Book(novels, folder)
	if err != nil {
		t.Fatalf("%s: %v", folder, err)
	}
	return found
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func titlesOf(chapters []model.Chapter) string {
	var out []string
	for _, chapter := range chapters {
		out = append(out, chapter.Title)
	}
	return strings.Join(out, "|")
}

// brief is a book in one line, to compare.
func brief(b model.BookEntry) string {
	state := "whole"
	if b.Again {
		state = "again"
	}
	return fmt.Sprintf("%s by %q read by %q, %+v, %d %s, %d broken, %d files, %s", b.Title, b.Authors, b.Narrators, b.Series, b.Audio, b.Format, b.Broken, len(b.Files), state)
}

func wantBrief(t *testing.T, got model.BookEntry, want string) {
	t.Helper()
	if brief(got) != want {
		t.Errorf("%s\nwant %s", brief(got), want)
	}
}

// A book as Kontor writes it comes back whole, its chapters read by ffmpeg.
// Reading changes no file.
func TestScanOwnBook(t *testing.T) {
	s, lib := fresh(t)
	reader, err := ffmpeg.New(ffmpeg.Program)
	if err != nil {
		t.Skipf("no ffmpeg here: %v", err)
	}
	s.UseChapters(reader)
	written := model.Book{Title: "Fog", Authors: []string{"Ann Lee", "Cy Orr"}, Narrators: []string{"Bob Ray"}, ASIN: "B01", Language: "german",
		Series: []model.BookSeries{{Name: "Water", Part: "2.5"}}, Date: "2021", Description: "Wet."}
	const folder = "Ann Lee/Water/Band 2.5 - 2021 - Fog {Bob Ray}"
	testkit.Audio(t, filepath.Join(lib, folder, "Fog.m4b"), plan.BookTags(written))
	write(t, filepath.Join(lib, folder, "cover.jpg"), string(testkit.Cover(t)))
	before := testkit.Tree(t, lib)

	scanned(t, s, Result{Books: 1, Read: 1})
	got := book(t, s, folder)
	if len(got.Chapters) != 2 || got.Chapters[0].Start != 0 || got.Chapters[1].Start == 0 || got.Chapters[1].Title == "" {
		t.Errorf("chapters: %+v", got.Chapters)
	}
	wantBrief(t, got, `Fog by ["Ann Lee" "Cy Orr"] read by ["Bob Ray"], [{Name:Water Part:2.5}], 1 m4b, 0 broken, 2 files, whole`)
	if got.Length == 0 || got.Color == "" || got.Unchaptered {
		t.Errorf("%+v", got)
	}
	got.Book.Length = 0
	if !reflect.DeepEqual(got.Book, written) {
		t.Errorf("%+v\nwant %+v", got.Book, written)
	}
	if thumb, err := s.Thumb(novels, folder); err != nil || len(thumb) == 0 {
		t.Errorf("thumb: %d bytes, %v", len(thumb), err)
	}

	scanned(t, s, Result{Books: 1})
	if !maps.Equal(testkit.Tree(t, lib), before) {
		t.Error("the scan changed files")
	}
}

// The books that are there already: many mp3, no tags, old encodings, files
// that are none. Each is shown, none stops the scan.
func TestScanMessyBooks(t *testing.T) {
	s, lib := fresh(t)
	reader := &told{}
	s.UseChapters(reader)
	for _, n := range []int{10, 2, 1} {
		testkit.Audio(t, filepath.Join(lib, "Bo/Sea", fmt.Sprintf("%d.mp3", n)), model.Tags{"ALBUM": {"Sea"}, "TITLE": {"Sea"}, "TVSHOW": {"Wet"}})
	}
	write(t, filepath.Join(lib, "Bo/Sea/Desc.txt"), "\xdcber das Meer")
	write(t, filepath.Join(lib, "Bo/Sea/reader.txt"), "J\xf6rg; Di\n")
	write(t, filepath.Join(lib, "Bo/Sea/front.png"), "no picture")
	testkit.Audio(t, filepath.Join(lib, "Cy/Saga/Bare/part.mp3"), nil)
	write(t, filepath.Join(lib, "Di/Broken/book.m4b"), "no sound")
	write(t, filepath.Join(lib, "Di/Notes/readme.txt"), "no book")

	scanned(t, s, Result{Books: 3, Read: 3})
	sea := book(t, s, "Bo/Sea")
	if got := titlesOf(sea.Chapters); got != "1|2|10" || sea.Chapters[2].Start != 2*sea.Length/3 {
		t.Errorf("chapters: %+v of %v", sea.Chapters, sea.Length)
	}
	wantBrief(t, sea, `Sea by ["Bo"] read by ["Jörg" "Di"], [{Name:Wet Part:}], 3 mp3, 0 broken, 6 files, whole`)
	if sea.Description != "Über das Meer" || sea.Color != "" {
		t.Errorf("%+v", sea)
	}
	if last := sea.Files[len(sea.Files)-1].Name; sea.Files[0].Name != "1.mp3" || last != "reader.txt" {
		t.Errorf("files: %+v", sea.Files)
	}
	wantBrief(t, book(t, s, "Cy/Saga/Bare"), `Bare by ["Cy"] read by [], [], 1 mp3, 0 broken, 1 files, whole`)
	wantBrief(t, book(t, s, "Di/Broken"), `Broken by ["Di"] read by [], [], 1 m4b, 1 broken, 1 files, again`)
	if !slices.Equal(reader.asked, []string{"part.mp3"}) {
		t.Errorf("asked for the chapters of %q", reader.asked)
	}

	// Only what could not be read is read again.
	scanned(t, s, Result{Books: 3, Read: 1})
}

// The folders for discs are one book, disc by disc, with what lies above them.
func TestScanDiscs(t *testing.T) {
	s, lib := fresh(t)
	s.UseChapters(&told{chapters: []model.Chapter{{Title: "a"}, {Start: time.Second, Title: "b"}}})
	for _, name := range []string{"CD10/1.mp3", "CD2/1.mp3", "Disc 1/1.m4b"} {
		testkit.Audio(t, filepath.Join(lib, "Bo/Sea", name), model.Tags{"ALBUM": {"Sea"}, "TITLE": {name}, "TRACKNUMBER": {"1"}})
	}
	write(t, filepath.Join(lib, "Bo/Sea/desc.txt"), "Wet.")
	testkit.Audio(t, filepath.Join(lib, "CD1/x.mp3"), nil) // of no book above

	scanned(t, s, Result{Books: 2, Read: 2})
	if sea := book(t, s, "Bo/Sea"); titlesOf(sea.Chapters) != "CD2/1.mp3|CD10/1.mp3|a|b" || sea.Description != "Wet." || len(sea.Files) != 4 {
		t.Errorf("%+v", sea)
	}
	scanned(t, s, Result{Books: 2})
}

// Changed books are read, those gone are dropped; without the program for
// chapters a book waits for it.
func TestScanAgain(t *testing.T) {
	s, lib := fresh(t)
	one, two := filepath.Join(lib, "Ann/One"), filepath.Join(lib, "Ann/Two")
	for _, dir := range []string{one, two} {
		testkit.Audio(t, filepath.Join(dir, "b.m4b"), model.Tags{"ALBUM": {"x"}})
	}
	scanned(t, s, Result{Books: 2, Read: 2})
	scanned(t, s, Result{Books: 2})
	if !book(t, s, "Ann/One").Unchaptered {
		t.Error("not said that the chapters were not read")
	}

	reader := &told{err: errors.New("ffprobe is gone")}
	s.UseChapters(reader)
	scanned(t, s, Result{Books: 2, Read: 2})
	reader.err, reader.chapters = nil, []model.Chapter{{Title: "a"}}
	scanned(t, s, Result{Books: 2, Read: 2})
	if got := book(t, s, "Ann/One"); got.Unchaptered || got.Again || len(got.Chapters) != 1 {
		t.Errorf("%+v", got)
	}

	write(t, filepath.Join(one, "desc.txt"), "Wet.")
	if err := os.RemoveAll(two); err != nil {
		t.Fatal(err)
	}
	scanned(t, s, Result{Books: 1, Read: 1, Gone: 1})
	if _, err := s.Book(novels, "Ann/Two"); !errors.Is(err, ErrNoBook) {
		t.Errorf("the book that is gone: %v", err)
	}
}

// A library that is not mounted keeps its books and says why.
func TestScanNotMounted(t *testing.T) {
	for name, mark := range map[string]string{"adopted": "MARK", "never adopted": ""} {
		d, folders := testkit.Database(t), testkit.Folders(t)
		s := New([]Library{libraryOn(d, novels, folders)})
		lib := folders[model.RootLibrary]
		testkit.Audio(t, filepath.Join(lib, "Ann/One/b.m4b"), nil)
		if mark != "" {
			write(t, filepath.Join(lib, scan.MarkName), mark)
			if err := repos.NewMark(d).Of(novels).Set(mark); err != nil {
				t.Fatal(err)
			}
		}
		scanned(t, s, Result{Books: 1, Read: 1})

		away := lib + "-away"
		if err := os.Rename(lib, away); err != nil {
			t.Fatal(err)
		}
		refused := func(what string) {
			t.Helper()
			_, err := s.Scan(context.Background(), novels, atOnce)
			if err == nil {
				t.Errorf("%s, %s: scanned", name, what)
			}
			if p, _ := s.Progress(novels); p.Running || p.Err == "" {
				t.Errorf("%s, %s: progress %+v", name, what, p)
			}
			book(t, s, "Ann/One")
		}
		refused("no folder")
		if err := os.Mkdir(lib, 0o755); err != nil {
			t.Fatal(err)
		}
		refused("empty folder")

		if err := os.Remove(lib); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(away, lib); err != nil {
			t.Fatal(err)
		}
		scanned(t, s, Result{Books: 1})
		if p, _ := s.Progress(novels); p.Err != "" {
			t.Errorf("%s, back: %+v", name, p)
		}
	}
}

// A folder that carries a mark is read, but only kontor adopt makes it known.
func TestScanAdoptsNothing(t *testing.T) {
	d, folders := testkit.Database(t), testkit.Folders(t)
	write(t, filepath.Join(folders[model.RootLibrary], scan.MarkName), "MARK")
	s := New([]Library{libraryOn(d, novels, folders)})
	scanned(t, s, Result{})
	if mark, err := repos.NewMark(d).Of(novels).Get(); err != nil || mark != "" {
		t.Errorf("mark %q, %v", mark, err)
	}
}

// A mark that cannot be read is no proof, adopted or not: the books stay.
func TestScanMarkUnreadable(t *testing.T) {
	for name, mark := range map[string]string{"adopted": "MARK", "never adopted": ""} {
		d, folders := testkit.Database(t), testkit.Folders(t)
		lib := folders[model.RootLibrary]
		testkit.Audio(t, filepath.Join(lib, "Ann/One/b.m4b"), nil)
		if mark != "" {
			write(t, filepath.Join(lib, scan.MarkName), mark)
			if err := repos.NewMark(d).Of(novels).Set(mark); err != nil {
				t.Fatal(err)
			}
		}
		s := New([]Library{libraryOn(d, novels, folders)})
		scanned(t, s, Result{Books: 1, Read: 1})

		// A folder in its place, as root may read anything.
		if err := os.RemoveAll(filepath.Join(lib, scan.MarkName)); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(filepath.Join(lib, scan.MarkName), 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Scan(context.Background(), novels, atOnce); !errors.Is(err, syscall.EISDIR) {
			t.Errorf("%s: %v", name, err)
		}
		book(t, s, "Ann/One")
	}
}

// The same folder in two libraries is two books.
func TestLibrariesApart(t *testing.T) {
	d := testkit.Database(t)
	first, second := testkit.Folders(t), testkit.Folders(t)
	s := New([]Library{libraryOn(d, novels, first), libraryOn(d, "plays", second)})
	testkit.Audio(t, filepath.Join(first[model.RootLibrary], "Ann/One/b.m4b"), model.Tags{"ALBUM": {"Novel"}})
	testkit.Audio(t, filepath.Join(second[model.RootLibrary], "Ann/One/b.m4b"), model.Tags{"ALBUM": {"Play"}})
	scanned(t, s, Result{Books: 1, Read: 1})
	if cards, err := s.Cards("plays"); err != nil || len(cards) != 0 {
		t.Errorf("plays before their scan: %+v, %v", cards, err)
	}
	if _, err := s.Scan(context.Background(), "plays", atOnce); err != nil {
		t.Fatal(err)
	}
	if got := book(t, s, "Ann/One").Title; got != "Novel" {
		t.Errorf("the novels have %q", got)
	}
	if _, err := s.Cards("other"); !errors.Is(err, ErrNoLibrary) {
		t.Errorf("a library that is not there: %v", err)
	}
}

// Stopped halfway, a scan keeps what it has; the next goes on.
func TestScanStopped(t *testing.T) {
	s, lib := fresh(t)
	const count = 8
	for i := range count {
		testkit.Audio(t, filepath.Join(lib, fmt.Sprintf("Ann/%d/b.m4b", i)), nil)
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.UseChapters(stopping{cancel})
	if _, err := s.Scan(ctx, novels, atOnce); !errors.Is(err, context.Canceled) {
		t.Fatalf("stopped: %v", err)
	}
	s.UseChapters(&told{})
	if _, err := s.Scan(context.Background(), novels, atOnce); err != nil {
		t.Fatal(err)
	}
	if cards, err := s.Cards(novels); err != nil || len(cards) != count {
		t.Errorf("%d books, %v", len(cards), err)
	}
}

// stopping ends the scan at the first question.
type stopping struct{ cancel func() }

func (c stopping) Chapters(ctx context.Context, _ string) ([]model.Chapter, error) {
	c.cancel()
	return nil, ctx.Err()
}

func TestFind(t *testing.T) {
	in := func(author, series, part, title string) model.BookEntry {
		out := model.BookEntry{Folder: author + title, Book: model.Book{Title: title, Authors: []string{author}, Narrators: []string{"Zed"}}}
		if series != "" {
			out.Series = []model.BookSeries{{Name: series, Part: part}}
		}
		return out
	}
	all := []model.BookEntry{in("Bo", "Saga", "10", "C"), in("Bo", "Saga", "2", "D"), in("ann", "", "", "Fog 10"), in("Bo", "Saga", "2.5", "B"), in("Ann", "Wet", "1", "Fog 9")}
	for q, want := range map[Query]string{
		{}:                       "Fog 10 Fog 9 D B C",
		{Order: byTitle}:         "B C D Fog 9 Fog 10",
		{Order: bySeries}:        "D B C Fog 9 Fog 10",
		{Text: "sAgA"}:           "D B C",
		{Text: "zed", Order: ""}: "Fog 10 Fog 9 D B C",
		{Text: "nobody"}:         "",
	} {
		var got []string
		for _, b := range Find(all, q) {
			got = append(got, b.Title)
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%+v: %q, want %q", q, got, want)
		}
	}
}

// A folder that is not the library is found out before the lock is taken: one
// that does not answer would hold up every change.
func TestScanAsksBeforeLock(t *testing.T) {
	d, folders := testkit.Database(t), testkit.Folders(t)
	if err := repos.NewMark(d).Of(novels).Set("MARK"); err != nil {
		t.Fatal(err)
	}
	s := New([]Library{libraryOn(d, novels, folders)})
	_, err := s.Scan(context.Background(), novels, func(func() error) error {
		t.Error("took the lock")
		return nil
	})
	if !errors.Is(err, errOther) {
		t.Errorf("another folder: %v", err)
	}
}

// The disk may go while the scan waits for the lock: another folder in its
// place must not replace the books of an adopted library.
func TestScanSwappedWhileWaiting(t *testing.T) {
	d, folders := testkit.Database(t), testkit.Folders(t)
	lib := folders[model.RootLibrary]
	testkit.Audio(t, filepath.Join(lib, "Ann/One/b.m4b"), nil)
	write(t, filepath.Join(lib, scan.MarkName), "MARK")
	if err := repos.NewMark(d).Of(novels).Set("MARK"); err != nil {
		t.Fatal(err)
	}
	s := New([]Library{libraryOn(d, novels, folders)})
	scanned(t, s, Result{Books: 1, Read: 1})

	got, err := s.Scan(context.Background(), novels, func(look func() error) error {
		if err := os.Rename(lib, lib+"-away"); err != nil {
			t.Fatal(err)
		}
		testkit.Audio(t, filepath.Join(lib, "Bo/Other/b.m4b"), nil)
		return look()
	})
	if !errors.Is(err, errOther) {
		t.Errorf("another folder: %+v, %v", got, err)
	}
	if _, err := s.Book(novels, "Ann/One"); err != nil {
		t.Errorf("the book did not stay: %v", err)
	}
}

// Hidden files, as macOS leaves beside each file on a network drive, are no
// part of a book, nor a book of their own.
func TestScanHiddenFiles(t *testing.T) {
	s, lib := fresh(t)
	testkit.Audio(t, filepath.Join(lib, "Ann/Fog/Fog.m4b"), nil)
	for _, name := range []string{"Ann/Fog/._Fog.m4b", "Ann/Fog/._cover.jpg", "Ann/Fog/CD1/._1.mp3", "Bo/Left/._b.m4b", "Bo/Left/cover.jpg"} {
		write(t, filepath.Join(lib, name), "no sound")
	}
	s.UseChapters(&told{})
	scanned(t, s, Result{Books: 1, Read: 1})
	wantBrief(t, book(t, s, "Ann/Fog"), `Fog by ["Ann"] read by [], [], 1 m4b, 0 broken, 1 files, whole`)
	scanned(t, s, Result{Books: 1})
}

// Such files hide nothing of a book in discs, and a title may start with dots.
func TestScanBesideHidden(t *testing.T) {
	s, lib := fresh(t)
	testkit.Audio(t, filepath.Join(lib, "Ann/Disc/CD1/1.mp3"), nil)
	testkit.Audio(t, filepath.Join(lib, "Ann/Ewig/...und ewig.m4b"), nil)
	for name, content := range map[string]string{"._1.mp3": "no sound", "desc.txt": "Wet.", "reader.txt": "Bob", "cover.jpg": string(testkit.Cover(t))} {
		write(t, filepath.Join(lib, "Ann/Disc", name), content)
	}
	s.UseChapters(&told{})
	scanned(t, s, Result{Books: 2, Read: 2})
	disc := book(t, s, "Ann/Disc")
	wantBrief(t, disc, `Disc by ["Ann"] read by ["Bob"], [], 1 mp3, 0 broken, 4 files, whole`)
	if disc.Description != "Wet." || disc.Color == "" {
		t.Errorf("%+v", disc)
	}
	wantBrief(t, book(t, s, "Ann/Ewig"), `Ewig by ["Ann"] read by [], [], 1 m4b, 0 broken, 1 files, whole`)
}
