package books

import (
	"cmp"
	"context"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
)

// Is a folder one whole book? The tags of its files tell, which the run looks at
// before it moves one, and what lies around it, which the list shows already.

var (
	// systemFiles are of no book, nor is what macOS leaves beside each file, "._x".
	systemFiles = []string{".ds_store", "thumbs.db", "desktop.ini", ".directory", ".nomedia"}
	// peopleStems are the names of a picture of an author.
	peopleStems = []string{"author", "artist"}
)

// systemFolder is where a Synology keeps previews of the files beside it.
const systemFolder = "@eadir"

// What an album name says at its end of a disc, "Fog (CD 1)", "Fog_CD2 [Whole]",
// "Fog - Disc 2 of 3"; or of any part, "Fog, Teil 2", which may be a disc or a
// book of its own.
const (
	markOpen  = `(?i)[\s\-–—:,_(\[]+(?:(?:`
	markDisc  = `cd|dis[ck]`
	markPart  = markDisc + `|teil|part|pt\.?`
	markNo    = `)[ ._-]*(\d{1,3}|\b[ivx]+\b)(?:\s*(?:of|von|/)\s*\d{1,3})?`
	markFirst = `|(\d{1,3})\. ?(?:` // "Fog, 1. Teil"
	markEnd   = `))[\s)\]]*(?:[(\[][^)\]]*[)\]]\s*)*$`
)

var (
	discMark = regexp.MustCompile(markOpen + markDisc + markNo + markFirst + markDisc + markEnd)
	partMark = regexp.MustCompile(markOpen + markPart + markNo + markFirst + markPart + markEnd)
)

// romans are the numbers a mark may have in letters, "Part II".
var romans = []string{"", "i", "ii", "iii", "iv", "v", "vi", "vii", "viii", "ix", "x", "xi", "xii"}

// partNo is the number a title has at its end: "2" for "Fog, Teil 02", "Fog (Part
// II)" and "Fog, 2. Teil". "" without one.
func partNo(title string) string {
	found := partMark.FindStringSubmatch(strings.Join(strings.Fields(title), " "))
	if found == nil {
		return ""
	}
	no := strings.ToLower(found[1] + found[2])
	if i := slices.Index(romans, no); i > 0 {
		return strconv.Itoa(i)
	}
	return strings.TrimLeft(no, "0")
}

// unmarked is a title in the form to compare, without a mark at its end.
func unmarked(title string, mark *regexp.Regexp) string {
	return oneName(mark.ReplaceAllString(strings.Join(strings.Fields(title), " "), ""))
}

// mixed says whether the files name more than one album or author. A disc mark,
// case and Unicode form aside: "Fog (CD 1)" and "fog - Disc 2" are one. A file
// that names none says nothing.
func mixed(tracks []model.Track) bool {
	albums, authors := map[string]bool{}, map[string]bool{}
	for _, track := range tracks {
		book := plan.ReadBook(track.Tags)
		albums[unmarked(book.Title, discMark)] = true
		authors[writers(book.Authors)] = true
	}
	delete(albums, "")
	delete(authors, "")
	return len(albums) > 1 || len(authors) > 1
}

// writers is a list of names in the form to compare.
func writers(names []string) string {
	return oneName(strings.Join(slices.Sorted(slices.Values(names)), ";"))
}

// partsOf says which books are parts of one that lie in folders of their own,
// side by side: of one author, with titles that differ only in the mark. again
// says that another one has the same number: two copies of a part.
//
//	Ann/Nebel/CD1 Fog: "Fog (CD 1)", Ann/Nebel/CD2 Fog: "Fog (CD 2)"
func partsOf(cards []model.BookEntry) (parts, again []bool) {
	keys, numbers := make([]string, len(cards)), map[string]map[string]int{}
	for i, book := range cards {
		title := unmarked(book.Title, partMark)
		keys[i] = strings.Join([]string{path.Dir(book.Folder), writers(book.Authors), title}, "\n")
		if numbers[keys[i]] == nil {
			numbers[keys[i]] = map[string]int{}
		}
		numbers[keys[i]][partNo(book.Title)]++
	}
	parts, again = make([]bool, len(cards)), make([]bool, len(cards))
	for i, key := range keys {
		parts[i] = len(numbers[key]) > 1
		again[i] = numbers[key][partNo(cards[i].Title)] > 1
	}
	return parts, again
}

// parents are the folders of a library that books lie in, at any depth, and
// those of the books.
type parents struct {
	holds map[string]int    // how many books, one that is the folder included
	books map[string]bool   // the folders of the books
	forms map[string]string // sameName → as the library has it
}

func parentsOf(cards []model.BookEntry) parents {
	out := parents{holds: map[string]int{}, books: map[string]bool{}, forms: map[string]string{}}
	for _, book := range cards {
		out.books[book.Folder] = true
		for _, up := range append(slices.Collect(above(book.Folder)), book.Folder) {
			out.holds[up]++
			if form := sameName(up); out.forms[form] == "" {
				out.forms[form] = up
			}
		}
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

// ofMany says whether a folder above a book is that of its author or series, by
// the tags or the path rules. One that is called like the book may be the book's.
func (f FolderFix) ofMany(up string) bool {
	if slices.ContainsFunc(f.book.Authors, func(name string) bool { return isName(up, name) }) {
		return true
	}
	if isName(up, unmarked(f.book.Title, discMark)) || isName(up, f.book.Title) {
		return false
	}
	return slices.Contains(slices.Collect(above(oneName(f.Want))), oneName(up)) ||
		slices.ContainsFunc(f.book.Series, func(one model.BookSeries) bool { return isName(up, one.Name) })
}

// Beside are files of no book, and the deepest folder above them that holds
// books: they may be of any book in it, and would stay behind. If that folder is
// a book itself, they are its own and in nobody's way.
//
//	Ann/Nebel/Audio/a.m4b                      the book
//	Ann/Nebel/cover.jpg, Ann/Nebel/Text/x.pdf  At Ann/Nebel
//	Ann/Extras/map.pdf                         At Ann
//	Ann/Rain/desc.txt                          of the books in Ann/Rain, not of this
//	Ann/b.m4b                                  a book in Ann: now the map is its own
type Beside struct {
	At    string
	Files []string // by their paths in the library
}

// besides is what lies around the books, by the deepest folder that holds books.
type besides struct {
	files map[string]stray
	shut  map[string][]string // the folders that cannot be read
}

// stray are the files of no book in a folder.
type stray struct {
	all    []string
	others []string // without the pictures that lie in that very folder
}

// besides looks for the files of no book in a folder and all below it: the list
// asks for the whole library, a run for what is around one book, and both get the
// same of it. Only folders are read, and none that is all one book's.
func (l *shelf) besides(ctx context.Context, folder string, up parents) (besides, error) {
	skip := func(at string) bool {
		return up.books[at] && up.holds[at] == 1 || path.Dir(at) == "." && up.holds[at] == 0
	}
	names, shut, err := scan.Outside(ctx, l.Folders, model.Place{Root: model.RootLibrary, Rel: folder}, skip)
	if err != nil {
		return besides{}, err
	}

	out := besides{files: map[string]stray{}, shut: map[string][]string{}}
	for _, name := range names {
		at := up.around(path.Dir(name))
		if at == "." || up.books[at] || ofNoBook(name) {
			continue
		}
		one := out.files[at]
		one.all = append(one.all, name)
		if path.Dir(name) != at || !isPicture(name) {
			one.others = append(one.others, name)
		}
		out.files[at] = one
	}
	for _, name := range shut {
		if at := up.around(name); at == name || !up.books[at] {
			out.shut[at] = append(out.shut[at], name)
		}
	}
	return out, nil
}

// around is the folder itself, or the deepest one above it, that holds a book; "."
// without any.
func (p parents) around(folder string) string {
	for folder != "." && p.holds[folder] == 0 {
		folder = path.Dir(folder)
	}
	return folder
}

// holds says why what lies around a book keeps it, or nothing. In a folder that
// cannot be read may lie what is its own.
func (b besides) holds(fix FolderFix) FixSkip {
	out := FixSkip{Folder: fix.Folder, Want: fix.Want}
	for up := range above(fix.Folder) {
		out.Files = append(out.Files, b.shut[up]...)
	}
	if out.Files != nil {
		out.Why = fixShut
	} else if out.Beside = b.of(fix); out.Beside != nil {
		out.Why = fixBeside
	}
	return out
}

// of are the files that hold a book back: all in the folders above it. The folder
// of its author or series may keep its pictures.
func (b besides) of(fix FolderFix) (out []Beside) {
	for up := range above(fix.Folder) {
		files := b.files[up].all
		if fix.ofMany(up) {
			files = b.files[up].others
		}
		if len(files) > 0 {
			out = append(out, Beside{At: up, Files: files})
		}
	}
	return out
}

func isPicture(name string) bool { return model.PictureExts[strings.ToLower(path.Ext(name))] }

// ofNoBook says whether a file is surely not a book's, wherever it lies: one of
// the system, or a picture of an author.
func ofNoBook(name string) bool {
	name = strings.ToLower(name)
	base := path.Base(name)
	return strings.HasPrefix(base, "._") || slices.Contains(systemFiles, base) || slices.Contains(strings.Split(name, "/"), systemFolder) ||
		isPicture(base) && slices.Contains(peopleStems, strings.TrimSuffix(base, path.Ext(base)))
}

// Holdup is Beside with the books it holds back.
type Holdup struct {
	Beside
	Books []string
}

// Top is the folder of the library it lies in: moved out of there, it holds
// back none of its books.
func (h Holdup) Top() string { return top(h.At) }

// Picture is the name for the first picture if it is one of the author, or "".
func (h Holdup) Picture() string {
	i := slices.IndexFunc(h.Files, isPicture)
	if i < 0 {
		return ""
	}
	return peopleStems[0] + strings.ToLower(path.Ext(h.Files[i]))
}

// Sounds says whether audio is among it: no part of any of the books.
func (h Holdup) Sounds() bool { return slices.ContainsFunc(h.Files, scan.Music) }

// Rest says whether there is more than audio, which may be of a book.
func (h Holdup) Rest() bool {
	return slices.ContainsFunc(h.Files, func(name string) bool { return !scan.Music(name) })
}

// top is the first folder of a path.
func top(folder string) string {
	first, _, _ := strings.Cut(folder, "/")
	return first
}

// Holdups turns the books held back by files around: each file once, however
// many books wait for it.
func Holdups(left []FixSkip) (out []Holdup) {
	at := map[string]int{}
	for _, one := range left {
		for _, files := range one.Beside {
			// In one folder the pictures count or not, so the number tells which.
			key := fmt.Sprintf("%s\n%d", files.At, len(files.Files))
			i, known := at[key]
			if !known {
				i, at[key] = len(out), len(out)
				out = append(out, Holdup{Beside: files})
			}
			out[i].Books = append(out[i].Books, one.Folder)
		}
	}
	return out
}
