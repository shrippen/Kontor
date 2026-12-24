package books

import (
	"path"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"kontor/internal/files/scan"
	"kontor/internal/model"
)

// unclear is a book of a library of which the catalogue does not surely know which it is.
type unclear struct {
	library string
	card    model.BookEntry
	names   []string // of its files
	// any means it can be any book of its author, or any its names tell of: a file is
	// damaged, or there are several m4b, each maybe a book. Else only its ASIN is missing.
	any bool
}

// sort keeps what is unclear of a book. One that cannot be read just now, for want of a
// right or as the disk fails, can be any: then all wait.
func (r *round) sort(lib *shelf, card model.BookEntry, files []model.File) error {
	several := card.Audio > 1 && slices.Contains([]string{m4b[1:], model.CodecMixed}, card.Format)
	if card.Broken == 0 && card.ASIN != "" && !several {
		return nil
	}
	one := unclear{library: lib.Name, card: card, any: several || card.Broken > 0}
	for _, file := range files {
		one.names = append(one.names, file.Name)
	}
	r.unclear = append(r.unclear, one)
	if card.Broken == 0 {
		return nil
	}

	whole, err := lib.Books.Get(card.Folder)
	if err != nil {
		return err
	}
	for _, file := range whole.Files {
		if file.Problem != "" && !lib.damaged(card.Folder, file.File) {
			r.care = joinWith(r.care, lib.Name+": "+path.Join(card.Folder, file.Name))
		}
	}
	return nil
}

// damaged says whether a file the scan could not read is broken for good: all of it can
// be read, and still it tells nothing. That is kept, as a look may take long.
func (l *shelf) damaged(folder string, file model.File) bool {
	place := model.Place{Root: model.RootLibrary, Rel: path.Join(folder, file.Name)}
	known := model.File{Name: place.Rel, Size: file.Size, Changed: file.Changed.UTC().Round(0)}
	if _, ok := l.broken.Load(known); ok {
		return true
	}
	if _, _, err := scan.Check(l.Folders, place); err != nil {
		return false
	}
	found, err := scan.Read(l.Folders, model.Place{Root: place.Root, Rel: folder}, []model.File{file})
	if err != nil || len(found.Tracks) == 0 || found.Tracks[0].Problem == "" {
		return false // it can be read by now: the next scan says which book it is
	}
	l.broken.Store(known, true)
	return true
}

// alike names a book of a library that may be this one, or "".
func (r round) alike(book model.WaitingBook) string {
	for _, one := range r.unclear {
		if one.like(book.Wanted()) {
			return one.library + ": " + one.card.Folder
		}
	}
	return ""
}

// like compares generously, as a wrong yes only has a book wait:
//
//	damaged, "Ann Lee/x"                 like any by "Lee, Ann"
//	damaged, "x/2020 - FOG {Bob Ray}"    like "Fog"
//	no ASIN, "Fog. A Novel" by Ann Lee   like "Fog" by Ann Lee
func (u unclear) like(book model.Book) bool {
	folder := strings.Split(u.card.Folder, "/")
	title, writer := words(book.Title), words(strings.Join(book.Authors, " "))
	last := words(folder[len(folder)-1])
	named := within(title, last) || within(title, words(u.card.Title)) || within(last, title) || within(words(u.card.Title), title) ||
		slices.ContainsFunc(u.names, func(name string) bool { return within(title, words(name)) })
	if !u.any && u.card.AuthorFrom != model.FromTags {
		return named // who wrote it is only guessed
	}

	wrote := common(writer, words(strings.Join(u.card.Authors, " ")))
	if !u.any {
		return named && wrote
	}
	return named || wrote || common(writer, words(folder[0]))
}

// words is a text as its words alone: "Ender's Übung_2" is " enders ubung 2 ".
func words(text string) string {
	out := strings.Map(func(r rune) rune {
		switch {
		case unicode.Is(unicode.Mn, r), r == '\'', r == '’':
			return -1
		case unicode.IsLetter(r), unicode.IsDigit(r):
			return unicode.ToLower(r)
		}
		return ' '
	}, norm.NFD.String(text))
	return " " + strings.Join(strings.Fields(out), " ") + " "
}

// within says whether one text stands in the other. One without a word may be any.
func within(one, other string) bool {
	return strings.TrimSpace(one) == "" || strings.Contains(other, one)
}

// shortName is the longest word that two names may share by chance, as "de".
const shortName = 2

// common says whether two names share a word, or one has none to compare.
func common(one, other string) bool {
	a, b := strings.Fields(one), strings.Fields(other)
	short := func(word string) bool { return utf8.RuneCountInString(word) <= shortName }
	a, b = slices.DeleteFunc(a, short), slices.DeleteFunc(b, short)
	return len(a) == 0 || len(b) == 0 || slices.ContainsFunc(a, func(word string) bool { return slices.Contains(b, word) })
}
