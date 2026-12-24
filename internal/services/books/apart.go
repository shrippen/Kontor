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

var (
	// systemFiles are of no book, nor is what macOS leaves beside each file, "._x".
	systemFiles = []string{".ds_store", "thumbs.db", "desktop.ini"}
	// peopleStems are the names of a picture of an author.
	peopleStems = []string{"author", "artist"}
)

// What an album name says at its end of a disc, "Fog (CD 1)", "Fog_CD2 [Whole]",
// "Fog - Disc 2 of 3"; or of any part, "Fog, Teil 2", which may be a disc or a
// book of its own.
const (
	markOpen  = `(?i)[\s\-–—:,_(\[]+(?:`
	markWords = `cd|dis[ck]`
	markEnd   = `)[ ._-]*(?:\d{1,3}|\b[ivx]+\b)(?:\s*(?:of|von|/)\s*\d{1,3})?[\s)\]]*(?:[(\[][^)\]]*[)\]]\s*)*$`
)

var (
	discMark = regexp.MustCompile(markOpen + markWords + markEnd)
	partMark = regexp.MustCompile(markOpen + markWords + `|teil|part` + markEnd)
)

// unmarked is a title in the form to compare, without a mark at its end.
func unmarked(title string, mark *regexp.Regexp) string {
	return oneName(mark.ReplaceAllString(strings.Join(strings.Fields(title), " "), ""))
}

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
// side by side: of one author, with titles that differ only in the mark.
//
//	Ann/Nebel/CD1 Fog: "Fog (CD 1)", Ann/Nebel/CD2 Fog: "Fog (CD 2)"
func partsOf(cards []model.BookEntry) []bool {
	keys, count, marked := make([]string, len(cards)), map[string]int{}, map[string]bool{}
	for i, book := range cards {
		title := unmarked(book.Title, partMark)
		keys[i] = strings.Join([]string{path.Dir(book.Folder), writers(book.Authors), title}, "\n")
		count[keys[i]]++
		marked[keys[i]] = marked[keys[i]] || partMark.MatchString(book.Title)
	}
	out := make([]bool, len(cards))
	for i, key := range keys {
		out[i] = count[key] > 1 && marked[key]
	}
	return out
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

// noneBeside refuses a book if a file lies in a folder above it, or in one
// beside it that holds no book: it may be the book's, and would stay behind. How
// many books lie there does not count, or the last one of a run would be told
// another reason than the first.
//
//	Ann/Nebel/Audio/a.m4b, Ann/Nebel/cover.jpg, Ann/Nebel/Extras/map.pdf
func (l *shelf) noneBeside(fix FolderFix) error {
	for up := range above(fix.Folder) {
		place := model.Place{Root: model.RootLibrary, Rel: up}
		dirs, list, odd, err := scan.Level(l.Folders, place)
		if err != nil {
			return err
		}
		for _, file := range list {
			odd = append(odd, file.Name)
		}
		slices.Sort(odd)
		many := fix.ofMany(up)
		for _, name := range odd {
			if !mayStay(name, many) {
				return beside(path.Join(up, name))
			}
		}
		if many || up != path.Dir(fix.Folder) {
			continue
		}
		for _, dir := range dirs {
			if err := l.noneIn(path.Join(up, dir), fix.up); err != nil {
				return err
			}
		}
	}
	return nil
}

// noneIn refuses files in a folder without a book.
func (l *shelf) noneIn(folder string, up parents) error {
	if up.holds[folder] > 0 {
		return nil
	}
	names, err := scan.Every(l.Folders, model.Place{Root: model.RootLibrary, Rel: folder})
	if err != nil {
		return err
	}
	for _, name := range names {
		if !mayStay(path.Base(name), false) {
			return beside(path.Join(folder, name))
		}
	}
	return nil
}

// mayStay says whether a file above a book is surely not the book's: one of the
// system, a picture of an author, or in a folder of many any picture.
func mayStay(name string, many bool) bool {
	name = strings.ToLower(name)
	if strings.HasPrefix(name, "._") || slices.Contains(systemFiles, name) {
		return true
	}
	ext := path.Ext(name)
	return model.PictureExts[ext] && (many || slices.Contains(peopleStems, strings.TrimSuffix(name, ext)))
}
