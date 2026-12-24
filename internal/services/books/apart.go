package books

import (
	"cmp"
	"path"
	"regexp"
	"slices"
	"strings"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
)

// Is a folder one whole book? The catalogue does not know, so the run looks
// before it moves one: at the tags of its files, and at what lies beside it.

// systemFiles are of no book, like those whose name begins with a dot.
var systemFiles = []string{"thumbs.db", "desktop.ini"}

// discMark is what an album name says of a disc at its end: "Fog (CD 1)",
// "Fog - Disc 2 of 3".
var discMark = regexp.MustCompile(`(?i)[\s\-–—:,(\[]+(?:cd|dis[ck])[ ._-]*\d{1,3}(?:\s*(?:of|von|/)\s*\d{1,3})?[\s)\]]*$`)

// beside is the error for a book that would leave this file behind.
type beside string

func (b beside) Error() string { return "may belong to the book: " + string(b) }

// mixed says whether the files name more than one album or author. A disc mark,
// case and Unicode form aside: "Fog (CD 1)" and "fog - Disc 2" are one. A file
// that names none says nothing.
func mixed(tracks []model.Track) bool {
	albums, authors := map[string]bool{}, map[string]bool{}
	for _, track := range tracks {
		book := plan.ReadBook(track.Tags)
		slices.Sort(book.Authors)
		albums[oneName(discMark.ReplaceAllString(strings.Join(strings.Fields(book.Title), " "), ""))] = true
		authors[oneName(strings.Join(book.Authors, ";"))] = true
	}
	delete(albums, "")
	delete(authors, "")
	return len(albums) > 1 || len(authors) > 1
}

// parents are the folders of a library that books lie in, at any depth, and
// those of the books.
type parents struct {
	holds map[string]int    // how many books, one that is the folder included
	forms map[string]string // sameName → as the library has it
}

func parentsOf(cards []model.BookEntry) parents {
	out := parents{holds: map[string]int{}, forms: map[string]string{}}
	for _, book := range cards {
		for _, up := range append(slices.Collect(above(book.Folder)), book.Folder) {
			out.holds[up]++
			if form := sameName(up); out.forms[form] == "" {
				out.forms[form] = up
			}
		}
	}
	return out
}

// lone is the highest folder above a book that is the book's alone, "" if there
// is none.
//
//	Ann/Nebel/Audio/a.m4b, Ann/Nebel/cover.jpg ─► Ann/Nebel
//
// The folder of an author or a series is not, by the tags or the path rules,
// though it holds one book only: its picture is not the book's. A series that is
// called like the book may be either.
func (p parents) lone(book model.BookEntry, want string) (out string) {
	wanted := slices.Collect(above(oneName(want)))
	for up := range above(book.Folder) {
		author := slices.ContainsFunc(book.Authors, func(name string) bool { return isName(up, name) })
		series := slices.ContainsFunc(book.Series, func(one model.BookSeries) bool { return isName(up, one.Name) })
		if p.holds[up] > 1 || author || !isName(up, book.Title) && (series || slices.Contains(wanted, oneName(up))) {
			break
		}
		out = up
	}
	return out
}

// spelled writes the folders above a wanted one as the library has them, if only
// the Unicode form differs: else an author would get a second folder that looks
// the same.
func (p parents) spelled(want string) string {
	out := ""
	for _, name := range strings.Split(path.Dir(want), "/") {
		next := path.Join(out, name)
		if p.holds[next] == 0 {
			next = cmp.Or(p.forms[sameName(next)], next)
		}
		out = next
	}
	return path.Join(out, path.Base(want))
}

func isName(folder, name string) bool { return oneName(path.Base(folder)) == oneName(name) }

// noneBeside refuses a book if a file lies in the folder above that is its
// alone, but not in its own: it would stay behind.
func (l *shelf) noneBeside(fix FolderFix) error {
	if fix.lone == "" {
		return nil
	}
	names, err := scan.Every(l.Folders, model.Place{Root: model.RootLibrary, Rel: fix.lone})
	if err != nil {
		return err
	}
	for _, name := range names {
		file, base := path.Join(fix.lone, name), strings.ToLower(path.Base(name))
		if !inside(fix.Folder, file) && !strings.HasPrefix(base, ".") && !slices.Contains(systemFiles, base) {
			return beside(file)
		}
	}
	return nil
}
