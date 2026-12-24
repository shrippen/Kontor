package books

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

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
			out = path.Join(out, any("Nebel", "Audio", "MP3", "Extras", ".old", "Rain", "Fog", "@eaDir"))
		}
		return out
	}
	books = map[string]audio{}
	for i := range 2 + dice.IntN(4) {
		at := folder(4)
		if strings.Contains(at, ".old") || strings.Contains(at, "@eaDir") {
			at = "Ann/Nebel/Audio" // no book lies hidden
		}
		books[path.Join(at, "a.m4b")] = audio{fmt.Sprintf("Fog %d", i), any("Ann", "Bob")}
	}
	for range dice.IntN(6) {
		others = append(others, path.Join(folder(5), any("cover.jpg", "desc.txt", "author.PNG", ".DS_Store", ".directory", "map.pdf", "x.jpg", ".note")))
	}
	return books, others
}

// strays works out anew, from names alone, which files keep a book: no book has
// them, and a folder above the book is the closest one with a book in it.
func strays(book string, books map[string]audio, others []string) (out []string) {
	for _, file := range others {
		at := around(file, books)
		if at == "" || !strings.HasPrefix(book, at+"/") {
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

// around is the closest folder of a file with a book in it, "" if the file is a
// book's or there is none.
func around(file string, books map[string]audio) (at string) {
	for one := range books {
		one = path.Dir(one)
		if strings.HasPrefix(file, one+"/") {
			return ""
		}
		for up := path.Dir(file); up != "."; up = path.Dir(up) {
			if strings.HasPrefix(one+"/", up+"/") && len(up) > len(at) {
				at = up
			}
		}
	}
	return at
}

// movesAtOnce is movesAll without the pauses of AwaitFix.
func (w intake) movesAtOnce(t *testing.T, fixes []FolderFix) {
	t.Helper()
	var picks []Pick
	for _, fix := range fixes {
		picks = append(picks, fix.Pick)
	}
	if err := w.AskFolders(novels, picks); err != nil && len(picks) > 0 {
		t.Fatal(err)
	}
	for w.in.Fixes.Busy(askFix, novels) {
		time.Sleep(time.Millisecond)
	}
}

// However books and files lie: above the old place of a book that moved, no file
// is left that may be its own, and one that stays for such files names them all.
func TestMoveJungle(t *testing.T) {
	const trees = 150
	moved, held := 0, 0
	for seed := range uint64(trees) {
		books, others := jungle(rand.New(rand.NewPCG(seed, 1)))
		w := sound(t, books, others...)
		fixes, left, _, err := w.Folders(t.Context(), novels)
		if err != nil {
			t.Fatal(err)
		}
		for _, one := range left {
			if one.Why != fixBeside {
				continue
			}
			held++
			var named []string
			for _, files := range one.Beside {
				named = append(named, files.Files...)
			}
			slices.Sort(named)
			if want := strays(one.Folder, books, others); len(want) == 0 || !slices.Equal(named, want) {
				t.Errorf("tree %d %q %q\n%s names %q, want %q", seed, slices.Sorted(maps.Keys(books)), others, one.Folder, named, want)
			}
		}
		w.movesAtOnce(t, fixes)
		for _, fix := range fixes {
			if there, err := scan.Exists(w.folders[novels], model.Place{Root: model.RootLibrary, Rel: fix.Folder + "/a.m4b"}); err != nil || there {
				continue // it stayed, which harms nothing
			}
			moved++
			if behind := strays(fix.Folder, books, others); len(behind) > 0 {
				t.Errorf("tree %d %q\n%s left %q behind", seed, slices.Sorted(maps.Keys(books)), fix.Folder, behind)
			}
		}
	}
	t.Logf("%d moved, %d held back", moved, held)
	if moved < trees/2 || held < trees/4 {
		t.Errorf("%d moved, %d held back: the trees prove little", moved, held)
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
	_, left, _, err := w.Folders(t.Context(), novels)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, one := range Holdups(left) {
		got = append(got, fmt.Sprintf("%s %q %q %q", one.At, one.Files, one.Books, one.Picture()))
	}
	want := []string{`Ann ["Ann/all.pdf"] ["Ann/a" "Ann/b" "Ann/d/x"] ""`, `Ann ["Ann/all.pdf" "Ann/x.jpg"] ["Ann/c"] "author.jpg"`, `Ann/d ["Ann/d/note.txt"] ["Ann/d/x"] ""`}
	if !slices.Equal(got, want) {
		t.Errorf("%s", strings.Join(got, "\n"))
	}
}
