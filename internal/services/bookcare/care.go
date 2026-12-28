package bookcare

import (
	"path"
	"slices"
	"strings"

	"kontor/internal/model"
	"kontor/internal/services/books"
)

// Hints says what the books of a library need (G-07), going by the last scan.
// Nothing is changed.
func (s *Care) Hints(library string) ([]model.BookHint, error) {
	read, err := s.Read(library)
	if err != nil {
		return nil, err
	}
	return read.Hints(), nil
}

// Reading is a library's catalogue with the place of each book, read once for a
// page that asks both for its hints and its folders: with thousands of books a
// reading takes a good part of the page's time.
type Reading struct {
	care    *Care
	lib     *tended
	partial bool // asked before the books were read
	cards   []model.BookEntry
	files   map[string][]model.File
	rooms   []room
}

// Read reads the catalogue of a library.
func (s *Care) Read(library string) (Reading, error) {
	lib, err := s.shelf(library)
	if err != nil {
		return Reading{}, err
	}
	out, err := lib.read()
	out.care = s
	return out, err
}

func (l *tended) read() (out Reading, err error) {
	out = Reading{lib: l, partial: l.partial()}
	out.cards, out.files, out.rooms, err = l.known()
	return out, err
}

// Hints is Care.Hints of what was read.
func (r Reading) Hints() (hints []model.BookHint) {
	hints = make([]model.BookHint, 0, 2*len(r.cards)) // each is large: growing would copy them again and again
	for i, book := range r.cards {
		book.Files = asBook(r.files[book.Folder])
		before := len(hints)
		hints = hintsOf(hints, book, r.rooms[i])
		if r.rooms[i].shut != nil {
			// That its folder is another than the wanted one is still known.
			told := slices.DeleteFunc(hints[before:], func(h model.BookHint) bool { return h.Kind != model.BookHintFolder && slices.Contains(moving, h.Kind) })
			hints = hints[:before+len(told)]
		}
	}
	if r.partial {
		hints = slices.DeleteFunc(hints, func(h model.BookHint) bool { return slices.Contains(moving, h.Kind) })
	}
	return hints
}

// HintsOf returns the kinds of the Hints of one book.
func (s *Care) HintsOf(library, folder string) ([]model.HintKind, error) {
	hints, err := s.Hints(library)
	var kinds []model.HintKind
	for _, h := range hints {
		if h.Book.Folder == folder {
			kinds = append(kinds, h.Kind)
		}
	}
	return kinds, err
}

// Found is how many books of each library have a hint, each once.
func (s *Care) Found() (map[string]model.Count, error) {
	out := map[string]model.Count{}
	for _, library := range s.books.Names() {
		hints, err := s.Hints(library)
		if err != nil {
			return nil, err
		}
		blocks, err := s.books.Blocks(library)
		if err != nil {
			return nil, err
		}
		kinds := map[string][]model.HintKind{}
		for _, h := range hints {
			kinds[h.Book.Folder] = append(kinds[h.Book.Folder], h.Kind)
		}
		for _, block := range blocks {
			for _, folder := range slices.Concat(block.Folders, block.Files) {
				if kinds[folder] == nil { // it counts, but lacks neither folder nor cover
					kinds[folder] = []model.HintKind{}
				}
			}
		}
		out[library] = model.CountHints(kinds)
	}
	return out, nil
}

// known is what the catalogue has of all books: their files by folder, and where each
// belongs.
func (l *tended) known() (cards []model.BookEntry, files map[string][]model.File, rooms []room, err error) {
	if cards, err = l.Books.Cards(); err != nil {
		return nil, nil, nil, err
	}
	if files, err = l.Books.Files(); err != nil {
		return nil, nil, nil, err
	}
	shut, err := l.Books.Shut()
	if err != nil {
		return nil, nil, nil, err
	}
	return cards, files, l.rooms(cards, shut), nil
}

// rooms says of each of all the books of a library where it belongs, by its
// tags alone, and which others are in its way.
func (l *tended) rooms(cards []model.BookEntry, shut model.Shut) []room {
	spots, below := make([]spot, len(cards)), map[string]bool{} // the very folders others lie in
	out := make([]room, len(cards))
	for i, book := range cards {
		spots[i].folder = book.Folder
		if to, err := l.Place(book.Tagged().Clean()); err == nil {
			spots[i].want, out[i].name = path.Dir(to), path.Base(to)
		}
		for folder := range books.Above(book.Folder) {
			below[folder] = true
		}
	}
	occupied, hidden := taken(spots), shut.Set()
	for i, book := range cards {
		out[i] = room{want: spots[i].want, name: out[i].name, taken: occupied[i], holds: below[book.Folder], shut: hidden.By(book.Folder)}
		if spots[i].want != "" {
			out[i].shut = append(out[i].shut, hidden.By(spots[i].want)...)
		}
		slices.Sort(out[i].shut)
		out[i].shut = slices.Compact(out[i].shut)
	}
	return out
}

// moving are the hints that tell the owner to move or rename a folder.
var moving = []model.HintKind{model.BookHintNested, model.BookHintHolds, model.BookHintFiles, model.BookHintSeveral, model.BookHintOccupied, model.BookHintName, model.BookHintFolder}

// spot is where a book lies and where it belongs, "" when the rules cannot tell.
type spot struct{ folder, want string }

// taken says of each book whether the folder it belongs into is another's: the
// same as one of the two places of another book, above it or below it.
//
//	Ann/Fog      lies there, right
//	Ann/x        belongs into Ann/Fog        taken: the same folder
//	Ann/y        belongs into Ann/Fog/Sea    taken: it would lie in the other
//
// Names that differ only in case are one, as a file system may treat them so.
// The library itself is no place: a loose file there is in nobody's way.
func taken(spots []spot) []bool {
	at, below := map[string]int{}, map[string]int{} // how many places are this folder, and lie in it
	for _, one := range spots {
		for _, place := range one.places() {
			at[place]++
			for folder := range books.Above(place) {
				below[folder]++
			}
		}
	}

	out := make([]bool, len(spots))
	for i, one := range spots {
		if one.want == "" {
			continue
		}
		want := model.AnyCaseForm(one.want)
		n := at[want] + below[want]
		for folder := range books.Above(want) {
			n += at[folder]
		}
		for _, own := range one.places() {
			if own == want || inside(own, want) || inside(want, own) {
				n--
			}
		}
		out[i] = n > 0
	}
	return out
}

// places are the one or two places of a book.
func (s spot) places() []string {
	var out []string
	for _, folder := range []string{s.folder, s.want} {
		if name := model.AnyCaseForm(folder); name != "" && name != "." && !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out
}

// inside says whether a folder lies somewhere in another one.
func inside(outer, folder string) bool { return strings.HasPrefix(folder, outer+"/") }

// asBook are the files of a book as books.ProblemOf wants them: the audio first.
func asBook(files []model.File) []model.BookFile {
	var out []model.BookFile
	for _, file := range files {
		out = append(out, model.BookFile{File: file})
	}
	slices.SortStableFunc(out, func(a, b model.BookFile) int { return books.Rank(a) - books.Rank(b) })
	return out
}

// room is what the folder of a book and the one it belongs into have to do
// with other books.
type room struct {
	want  string     // where it belongs, "" when the rules cannot tell
	name  string     // of the m4b there
	taken bool       // want is another's, see taken
	holds bool       // others lie in the folder of the book
	shut  model.Shut // folders nobody may look into, at either place
}

// hintsOf adds to out what is known of one book, no more: a cover or a tag may lie in
// what could not be read.
func hintsOf(out []model.BookHint, book model.BookEntry, at room) []model.BookHint {
	out = append(out, folderHints(book, at)...)
	add := func(kind model.HintKind) { out = append(out, model.BookHint{Kind: kind, Book: book}) }
	if at.want == "" && !book.Again {
		add(model.BookHintNoPath)
	}
	if book.ASIN == "" && book.Broken < book.Audio {
		add(model.BookHintASIN)
	}
	if book.Color == "" && !book.Again {
		add(model.BookHintCover)
	}
	if book.DescOther {
		add(model.BookHintDesc)
	}
	return out
}

// folderHints are the hints for the folder of a book and the files in it. Each
// tells the owner to do something, so none is given that would harm this book:
// a folder that holds others is not to be moved.
func folderHints(book model.BookEntry, at room) (out []model.BookHint) {
	placed := at.want != "" && !book.Again
	right := placed && model.SameFolder(at.want, book.Folder)
	switch {
	case right && at.holds:
		return []model.BookHint{{Kind: model.BookHintHolds, Book: book}}
	case at.holds, book.Folder == ".", placed && inside(model.AnyCaseForm(book.Folder), model.AnyCaseForm(at.want)):
		return []model.BookHint{{Kind: model.BookHintNested, Book: book}}
	}
	if kind := filesHint(book, at.taken); kind != "" {
		out = append(out, model.BookHint{Kind: kind, Book: book})
	}
	if placed && !right {
		out = append(out, model.BookHint{Kind: model.BookHintFolder, Book: book, Want: at.want, Taken: at.taken})
	}
	return out
}

// filesHint is the hint for a book that is not one m4b. The inbox joins it
// unless it refuses the folder: for a name it cannot use, for what books.ProblemOf
// finds, or as the library has the folder already.
func filesHint(book model.BookEntry, taken bool) model.HintKind {
	if book.Audio == 1 && "."+book.Format == books.M4B {
		return ""
	}
	if books.BadName(book) {
		return model.BookHintName
	}
	audio := book.Files[:min(book.Audio, len(book.Files))]
	switch books.ProblemOf(audio, book.Broken) {
	case model.BookSeveral:
		return model.BookHintSeveral
	case model.BookBroken:
		return model.BookHintBroken
	}
	if taken {
		return model.BookHintOccupied
	}
	return model.BookHintFiles
}
