package books

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"kontor/internal/files/scan"
	"kontor/internal/model"
)

// jungle makes a random library: books at any depth, and files of all kinds
// anywhere.
func jungle(dice *rand.Rand) (books map[string]audio, others []string) {
	any := func(list ...string) string { return list[dice.IntN(len(list))] }
	folder := func(most int) string {
		out := any("Ann", "Bob", "Krimi")
		for range dice.IntN(most) {
			out = path.Join(out, any("Nebel", "Audio", "MP3", "Extras", ".old", "Rain", "Fog 1", "@eaDir"))
		}
		return out
	}
	books = map[string]audio{}
	for i := range 2 + dice.IntN(4) {
		at := folder(4)
		if strings.Contains(at, ".old") || strings.Contains(at, "@eaDir") {
			at = "Ann/Nebel/Audio" // no book lies hidden
		}
		if dice.IntN(20) == 0 {
			at = "." // loose in the library
		}
		books[path.Join(at, "a.m4b")] = audio{fmt.Sprintf("Fog %d", i), any("Ann", "Bob")}
	}
	for range dice.IntN(6) {
		others = append(others, path.Join(folder(5), any("cover.jpg", "desc.txt", "author.PNG", ".DS_Store", ".directory", "map.pdf", "x.jpg", ".note")))
	}
	return books, others
}

func upTo(n uint64) (out []uint64) {
	for seed := range n {
		out = append(out, seed)
	}
	return out
}

// strays works out anew, from names alone, which files keep a book: no book has
// them, and a folder above the book is the closest one with a book in it.
func strays(book string, books map[string]audio, others []string) (out []string) {
	for _, file := range others {
		at, owned := around(file, books)
		if at == "" || owned || !strings.HasPrefix(book, at+"/") {
			continue
		}
		base := path.Base(file)
		system := base == ".DS_Store" || base == ".directory" || base == "author.PNG" || strings.Contains(file, "@eaDir/")
		// The folder of an author is one level deep here, and no book has a series.
		mayStay := path.Dir(file) == at && at == books[book+"/a.m4b"].author && strings.HasSuffix(base, ".jpg")
		if !system && !mayStay && !slices.Contains(out, file) {
			out = append(out, file)
		}
	}
	slices.Sort(out)
	return out
}

// around is the deepest folder above a file that is a book or has one in it, ""
// without any. owned says that it is a book: the file is that one's.
func around(file string, books map[string]audio) (at string, owned bool) {
	for up := path.Dir(file); up != "."; up = path.Dir(up) {
		if _, owned := books[up+"/a.m4b"]; owned {
			return up, true
		}
		for one := range books {
			if strings.HasPrefix(one, up+"/") {
				return up, false
			}
		}
	}
	return "", false
}

// filled works out which files lie where a book belongs, without its own.
func filled(fix, want string, others []string) (out []string) {
	for _, file := range others {
		if strings.HasPrefix(file, want+"/") && !strings.HasPrefix(file, fix+"/") && !slices.Contains(out, file) {
			out = append(out, file)
		}
	}
	slices.Sort(out)
	return out
}

// movesAtOnce moves what is offered, and waits until that is done.
func (w intake) movesAtOnce(t *testing.T, fixes []FolderFix) {
	t.Helper()
	var picks []Pick
	for _, fix := range fixes {
		picks = append(picks, fix.Pick)
	}
	if err := w.AskFolders(novels, picks); err != nil && len(picks) > 0 {
		t.Fatal(err)
	}
	w.fixed()
}

// However books and files lie: as long as nobody touches the disk, each book that
// is offered moves, with all that is its own, and leaves nothing that may be. One
// that stays for files around names them all.
func TestMoveJungle(t *testing.T) {
	cases := seeds(1000, 300)
	var moved, held, full atomic.Int32
	t.Run("trees", func(t *testing.T) {
		for _, seed := range cases {
			t.Run(strconv.FormatUint(seed, 10), func(t *testing.T) {
				t.Parallel()
				books, others := jungle(rand.New(rand.NewPCG(seed, 1)))
				w := sound(t, books, others...)
				fixes, left := w.offers(t)
				for _, one := range left {
					switch one.Why {
					case fixBeside:
						held.Add(1)
						one.namesAll(t, books, others)
					case fixFull:
						full.Add(1)
						if want := filled(one.Folder, one.Want, others); len(want) == 0 || !slices.Equal(one.Files, want) {
							t.Errorf("%s names %q in %s, want %q", one.Folder, one.Files, one.Want, want)
						}
					}
				}
				w.movesAtOnce(t, fixes)
				for _, fix := range fixes {
					w.wentWhole(t, fix, books, others)
					moved.Add(1)
				}
				if t.Failed() {
					t.Logf("%q\n%q", slices.Sorted(maps.Keys(books)), others)
				}
			})
		}
	})
	t.Logf("%d moved, %d held back, %d places full", moved.Load(), held.Load(), full.Load())
	if n := int32(len(cases)); moved.Load() < n/2 || held.Load() < n/4 || full.Load() == 0 {
		t.Error("the trees prove little")
	}
}

func (f FixSkip) namesAll(t *testing.T, books map[string]audio, others []string) {
	t.Helper()
	var named []string
	for _, files := range f.Beside {
		named = append(named, files.Files...)
	}
	slices.Sort(named)
	if want := strays(f.Folder, books, others); len(want) == 0 || !slices.Equal(named, want) {
		t.Errorf("%s names %q, want %q", f.Folder, named, want)
	}
}

// wentWhole makes sure an offered book is where it belongs with all its files,
// and that no other may be its own.
func (w intake) wentWhole(t *testing.T, fix FolderFix, books map[string]audio, others []string) {
	t.Helper()
	there := func(name string) bool {
		found, err := scan.Exists(w.folders[novels], model.Place{Root: model.RootLibrary, Rel: name})
		return err == nil && found
	}
	if there(fix.Folder+"/a.m4b") || !there(fix.Want+"/"+fix.Name) {
		now, err := w.Fixing(novels)
		t.Errorf("%s was offered and stayed: %+v %v", fix.Folder, now.Skipped, err)
		return
	}
	if behind := strays(fix.Folder, books, others); len(behind) > 0 {
		t.Errorf("%s left %q behind", fix.Folder, behind)
	}
	for _, file := range others {
		if at, owned := around(file, books); owned && at == fix.Folder && !there(fix.Want+strings.TrimPrefix(file, at)) {
			t.Errorf("%s went without %s", fix.Folder, file)
		}
	}
}

// What comes after the list was made is seen before a book moves, and what the
// page advises helps without another scan.
func TestMoveBesideLate(t *testing.T) {
	w := sound(t, map[string]audio{"Ann/Nebel/Audio/1.m4b": {"Fog", "Ann"}})
	picks, _, _ := w.moves(t)
	write(t, w.annPath("Nebel/Text/cover.jpg"), "late")
	if err := w.AskFolders(novels, picks); err != nil {
		t.Fatal(err)
	}
	if got := w.ended(t); got != "0 of 1, Audio beside" {
		t.Error(got)
	}
	if err := os.Rename(w.annPath("Nebel/Text/cover.jpg"), w.annPath("Nebel/Audio/cover.jpg")); err != nil {
		t.Fatal(err)
	}
	if got := w.movesTold(t); got != "1 of 1" {
		t.Error(got)
	}
	if names, err := filepath.Glob(w.annPath("Fog/*")); err != nil || len(names) != 2 {
		t.Errorf("%q %v", names, err)
	}
}

// A file that holds back many books is told once.
func TestHoldups(t *testing.T) {
	w := sound(t, map[string]audio{"Ann/a/a.m4b": {"Fog", "Ann"}, "Ann/b/a.m4b": {"Sea", "Ann"}, "Ann/c/a.m4b": {"Sun", "Bob"}, "Ann/d/x/a.m4b": {"Ice", "Ann"}},
		"Ann/all.pdf", "Ann/x.jpg", "Ann/d/note.txt")
	_, left := w.offers(t)
	var got []string
	for _, one := range Holdups(left) {
		got = append(got, fmt.Sprintf("%s %q %q %q", one.At, one.Files, one.Books, one.Picture()))
	}
	want := []string{`Ann ["Ann/all.pdf"] ["Ann/a" "Ann/b" "Ann/d/x"] ""`, `Ann ["Ann/all.pdf" "Ann/x.jpg"] ["Ann/c"] "author.jpg"`, `Ann/d ["Ann/d/note.txt"] ["Ann/d/x"] ""`}
	if !slices.Equal(got, want) {
		t.Errorf("%s", strings.Join(got, "\n"))
	}
}
