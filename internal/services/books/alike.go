package books

import (
	"cmp"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/repos"
)

// A book of a library is clear only if it is known that its folder holds one book, and
// which: all its files were read, name one book, and that has a right ASIN. All else is
// unclear, for whatever reason, and is compared by all that is known of it:
//
//	clear                          the same ASIN, or the same authors and title
//	unclear                        that, or one that is like it
//	unclear, nothing to compare    can be any: all books of the inbox wait

// unclear is such a book.
type unclear struct {
	library, folder string
	one             bool     // it is one book by the tags of all its files: only the ASIN is missing
	titles          []string // all that is known, as words
	writers         []writer
}

// Block are the books of a library that hold all of the inbox, for one reason.
type Block struct {
	Library string
	Why     model.BookHeld // HeldCare, HeldName or HeldAuthor
	Folders []string
	Files   []string // instead of folders: those the catalogue does not have, so no page shows them
}

// shownBlocks is how many of them the page of a waiting book names; upkeep has all.
const shownBlocks = 3

// judge says what is unclear of a book of a library, or nil if nothing is. why is set if
// it cannot be compared.
func (l *shelf) judge(card model.BookEntry) (out *unclear, why model.BookHeld, err error) {
	one := card.Broken == 0 && namesOne(card)
	if one && draftASIN.MatchString(asinIn(card)) {
		return nil, "", nil
	}
	if card.Broken > 0 {
		if why, err = l.brokenBy(card); err != nil || why != "" {
			return nil, why, err
		}
	}

	folder := strings.Split(card.Folder, "/")
	of := unclear{library: l.Name, folder: card.Folder, one: one && card.AuthorFrom == model.FromTags && card.TitleFrom == model.FromTags}
	of.titles = []string{words(card.Title), words(folder[len(folder)-1])}
	of.writers = writersOf(card.Authors)
	all := card.Broken == 0 // each file says who wrote it
	for _, said := range card.Said {
		of.titles = append(of.titles, words(said.Title))
		of.writers = append(of.writers, writersOf(said.Authors)...)
		all = all && len(said.Authors) > 0
	}
	if above := folder[:len(folder)-1]; len(above) > 0 { // any may be the author: Krimis/Ann Lee/01
		of.writers = append(of.writers, writersOf(above)...)
	} else if !all {
		return nil, model.HeldAuthor, nil
	}
	return &of, "", nil
}

// locked are files that may be a book though Kontor cannot hear them.
var locked = []string{".aax", ".aaxc", ".aa", ".m4p", ".mp4"}

// unheard are the locked files of a library, which the catalogue does not have.
type unheard struct {
	unclear []unclear
	named   []string // with a name that is not UTF-8, so nothing to compare
}

// silent finds the folders with locked files that hold no audio and are no book: what
// lies beside the discs of a book is a part of it. Only names tell of them, and
// each may be that of the author or the title:
//
//	Ann Lee/2020 - Fog/x.aax    any by Ann Lee, any "Fog"
func silent(library string, books map[string][]model.File, folders ...map[string][]model.File) (out unheard) {
	for _, some := range folders {
		for folder, list := range some {
			files := lockedIn(list)
			if len(files) == 0 || sounds(list) || books[folder] != nil {
				continue
			}
			at := path.Join(folder, files[0]) // no page shows it: say which file
			if !utf8.ValidString(folder + strings.Join(files, "")) {
				out.named = append(out.named, strings.ToValidUTF8(at, "\ufffd"))
				continue
			}
			out.unclear = append(out.unclear, byNames(library, folder, at, files))
		}
	}
	slices.Sort(out.named)
	slices.SortFunc(out.unclear, func(a, b unclear) int { return cmp.Compare(a.folder, b.folder) })
	return out
}

func lockedIn(list []model.File) (out []string) {
	for _, file := range list {
		if !Hidden(file) && slices.Contains(locked, strings.ToLower(path.Ext(file.Name))) {
			out = append(out, file.Name)
		}
	}
	return out
}

func byNames(library, folder, at string, files []string) unclear {
	out := unclear{library: library, folder: at}
	if folder != "." {
		names := strings.Split(folder, "/")
		out.writers = writersOf(names)
		for _, name := range names {
			out.titles = append(out.titles, words(name))
		}
	}
	for _, name := range files {
		out.titles = append(out.titles, words(strings.TrimSuffix(name, path.Ext(name))))
	}
	return out
}

// namesOne says whether the files of a book name one: all the same ASIN, or authors and
// title, the disc aside. A single file is one book, whatever it says.
func namesOne(card model.BookEntry) bool {
	noASIN := slices.ContainsFunc(card.Said, func(said model.BookSaid) bool { return said.ASIN == "" })
	if card.Audio == 1 || !noASIN && asinIn(card) != "" {
		return true
	}
	titles, authors := Mixed(card.Said)
	open := slices.ContainsFunc(card.Said, func(said model.BookSaid) bool { return said.Title == "" || len(said.Authors) == 0 })
	return !titles && !authors && !open
}

// asinIn is the one ASIN the files of a book name, or "".
func asinIn(card model.BookEntry) string {
	out := ""
	for _, said := range card.Said {
		if out != "" && said.ASIN != "" && said.ASIN != out {
			return ""
		}
		out = cmp.Or(out, said.ASIN)
	}
	return out
}

// brokenBy says why a book with files the scan could not read cannot be compared: a name
// that is not UTF-8, or a file that cannot be read just now. "" if they are damaged.
func (l *shelf) brokenBy(card model.BookEntry) (model.BookHeld, error) {
	whole, err := l.Books.Get(card.Folder)
	switch {
	case errors.Is(err, repos.ErrNoBook):
		return model.HeldCare, nil // it changes just now
	case err != nil:
		return "", err
	case BadName(whole):
		return model.HeldName, nil
	}
	for _, file := range whole.Files {
		if file.Problem != "" && !l.damaged(card.Folder, file.File) {
			return model.HeldCare, nil
		}
	}
	return "", nil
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

// add sorts the books of a library.
func (r *round) add(lib *shelf, cards []model.BookEntry) error {
	for _, card := range cards {
		if card.Said == nil {
			r.old = lib.Name // the catalogue is older than Kontor keeps that; the next scan reads it
			continue
		}
		r.count(append(card.Said, model.BookSaid{Title: card.Title, Authors: card.Authors, ASIN: card.ASIN}))
		of, why, err := lib.judge(card)
		if err != nil {
			return err
		}
		if of != nil {
			r.unclear = append(r.unclear, *of)
		}
		if why != "" {
			r.block(lib.Name, card.Folder, why)
		}
	}
	if found := lib.silent.Load(); found != nil {
		r.unclear = append(r.unclear, found.unclear...)
		if len(found.named) > 0 {
			r.blocks = append(r.blocks, Block{Library: lib.Name, Why: model.HeldName, Files: found.named})
		}
	}
	own := slices.DeleteFunc(slices.Clone(r.blocks), func(b Block) bool { return b.Library != lib.Name })
	lib.blocks.Store(&own)
	return nil
}

func (r *round) block(library, folder string, why model.BookHeld) {
	i := slices.IndexFunc(r.blocks, func(b Block) bool { return b.Library == library && b.Why == why })
	if i < 0 {
		i, r.blocks = len(r.blocks), append(r.blocks, Block{Library: library, Why: why})
	}
	r.blocks[i].Folders = append(r.blocks[i].Folders, folder)
}

// Blocks are the books of a library that hold the whole inbox, by the last look for sure
// ones; none while read-only. No folder is touched.
func (s *Service) Blocks(library string) ([]Block, error) {
	lib, err := s.shelf(library)
	if err != nil {
		return nil, err
	}
	if found := lib.blocks.Load(); found != nil {
		return *found, nil
	}
	return nil, nil
}

// String names the first of the books.
func (b Block) String() string {
	all := slices.Concat(b.Folders, b.Files)
	out := b.Library + ": " + strings.Join(all[:min(len(all), shownBlocks)], ", ")
	if more := len(all) - shownBlocks; more > 0 {
		out += fmt.Sprintf(" (+%d)", more)
	}
	return strings.ToValidUTF8(out, "\ufffd")
}

// alike names a book of a library that may be this one, or "".
func (r round) alike(book model.WaitingBook) string {
	wanted := book.Wanted()
	title, writers := words(wanted.Title), writersOf(wanted.Authors)
	for _, one := range r.unclear {
		if one.like(title, writers) {
			return one.library + ": " + one.folder
		}
	}
	return ""
}

// like compares generously, as a wrong yes only has a book wait. One book by its tags is
// like another with both its names, any other with one of them:
//
//	no ASIN, "Fog. A Novel" by Ann Lee    "Fog" by A. Lee
//	damaged, "Lee, Ann/2020 - x"          any by Ann Lee
//	damaged, "x/2020 - FOG {Bob Ray}"     any "Fog"
func (u unclear) like(title string, writers []writer) bool {
	named := slices.ContainsFunc(u.titles, func(known string) bool { return within(title, known) || known != noWord && within(known, title) })
	wrote := slices.ContainsFunc(u.writers, func(known writer) bool { return slices.ContainsFunc(writers, known.like) })
	if u.one {
		return named && wrote
	}
	return named || wrote
}

// spelt gives the two ways to write a letter one form, after the marks are gone.
var spelt = strings.NewReplacer("ß", "ss", "ae", "a", "oe", "o", "ue", "u", "æ", "a", "ø", "o")

const noWord = "  "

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
	return " " + spelt.Replace(strings.Join(strings.Fields(out), " ")) + " "
}

// within says whether one text stands in the other. One without a word may be any.
func within(one, other string) bool { return one == noWord || strings.Contains(other, one) }

// writer is the name of an author, as words, and the last of them.
type writer struct{ all, last string }

func writersOf(names []string) (out []writer) {
	for _, name := range names {
		one := writer{all: words(name)}
		before, _, _ := strings.Cut(name, ",") // "Lee, Ann"
		if parts := strings.Fields(words(before)); len(parts) > 0 {
			one.last = " " + parts[len(parts)-1] + " "
		}
		out = append(out, one)
	}
	return out
}

// like says whether one of two writers has the last name of the other: Ann Lee, Lee, A.
// and "Ann Lee & Bob Ray" may be the same, Ann Lee and Ann Meyer are not.
func (w writer) like(other writer) bool {
	return w.last == "" || other.last == "" || strings.Contains(other.all, w.last) || strings.Contains(w.all, other.last)
}
