package bookcare

import (
	"context"
	"errors"
	"log/slog"
	"path"
	"slices"
	"strings"
	"unicode/utf8"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/services/books"
	"kontor/internal/services/change"
)

// FolderFix is a book that lies in another folder than the path rules want,
// and can be moved there.
type FolderFix struct {
	Pick
	Title string
	Want  string // the folder it belongs into
	// M4B is the audio file that also gets the name Name; "" when it has the
	// right one, or the book has several.
	M4B, Name string
	Audio     int             // audio files
	book      model.BookEntry // as the catalogue has it
	up        parents         // of all books
}

// to is where the m4b goes: placeNow must say the same.
func (f FolderFix) to() string { return path.Join(f.Want, f.Name) }

// FolderList is what a page shows of the books that do not lie where the path
// rules want them.
type FolderList struct {
	Fixes []FolderFix // can be moved, by folder
	Left  []FixSkip   // the others
	Can   bool        // changes are allowed at all
	// Looks says that Kontor still looks around the books, and Failed why it could
	// not: until it has, none is offered.
	Looks  bool
	Failed error
}

// Folders lists the books of a library that lie in the wrong folder. It reads no
// disk: what lies around them the last look tells, see look.go. Is there none, or
// an old one, it asks for another.
//
// A book whose place another one has is left out, even if that one is to move
// away: "Ann/A" may go once "Ann/B" is gone, in the next run. Two that have each
// other's place both stay.
func (s *Care) Folders(library string) (FolderList, error) {
	read, err := s.Read(library)
	if err != nil {
		return FolderList{}, err
	}
	return read.Folders()
}

// Folders is Care.Folders of what was read.
func (r Reading) Folders() (FolderList, error) {
	s, lib := r.care, r.lib
	fixes, left := r.misplaced()
	out := FolderList{Fixes: fixes, Left: left, Can: s.serving()}
	if _, looks := s.books.Queues(); looks == nil || len(fixes) == 0 {
		return out, nil
	}
	if out.Looks, out.Failed = s.looking(lib, fixes); out.Looks || out.Failed != nil {
		out.Fixes = nil
		return out, nil
	}
	out.Fixes, out.Left = lib.seen.sort(fixes, left)
	return out, nil
}

// misplaced is what the catalogue alone knows for Folders.
func (l *tended) misplaced() (fixes []FolderFix, left []FixSkip, err error) {
	read, err := l.read()
	if err != nil {
		return nil, nil, err
	}
	fixes, left = read.misplaced()
	return fixes, left, nil
}

// misplaced is tended.misplaced of what was read.
func (r Reading) misplaced() (fixes []FolderFix, left []FixSkip) {
	partial, cards, files, rooms := r.partial, r.cards, r.files, r.rooms
	up := parentsOf(cards)
	parts, again := partsOf(cards)
	way := waysOf(cards, rooms)
	for i, book := range cards {
		if model.SameFolder(rooms[i].want, book.Folder) {
			continue
		}
		book.Files = asBook(files[book.Folder])
		why := noMove(book, rooms[i], partial)
		if parts[i] && (why == "" || why == fixTaken && !again[i]) {
			why = fixParts
		}
		if why != "" {
			one := FixSkip{Folder: book.Folder, Why: why, Want: rooms[i].want, Files: rooms[i].inWay(why)}
			if why == fixTaken {
				one.By = way.of(i)
			}
			left = append(left, one)
			continue
		}
		fix := FolderFix{Title: book.Title, Want: up.spelled(rooms[i].want), up: up, Name: rooms[i].name, Audio: book.Audio, book: book}
		if first := book.Files[0].Name; book.Audio == 1 && books.IsM4B(first) && path.Base(first) != fix.Name {
			fix.M4B = first
		}
		fix.Pick = Pick{Folder: book.Folder, Seen: books.Shown(files[book.Folder], rooms[i].want, fix.M4B, fix.Name)}
		fixes = append(fixes, fix)
	}
	slices.SortFunc(fixes, func(a, b FolderFix) int { return strings.Compare(a.Folder, b.Folder) })
	slices.SortFunc(left, func(a, b FixSkip) int { return strings.Compare(a.Folder, b.Folder) })
	return fixes, left
}

// noMove says why a book is not moved, or "".
func noMove(book model.BookEntry, at room, partial bool) FixWhy {
	if why := noFix(book, at, partial); why != "" && why != fixTaken {
		return why
	}
	switch {
	case at.holds, book.Folder == ".", model.LiesBelow(model.AnyCaseForm(at.want), model.AnyCaseForm(book.Folder)):
		return fixHolds
	case at.taken:
		return fixTaken
	case books.BadName(book):
		return fixName
	case len(book.Files) == 0:
		return fixChanged
	case books.ProblemOf(book.Files[:min(book.Audio, len(book.Files))], book.Broken) != "":
		return fixSeveral
	}
	return ""
}

// AskFolders queues moving the picked books to where the path rules want them.
func (s *Care) AskFolders(library string, picks []Pick) error {
	return s.askFixes(library, picks, s.folders())
}

func (s *Care) folders() repair {
	return repair{
		kind: model.BookHintFolder,
		// What the last look saw holds here, however old: the run looks again.
		offers: func(library string) (picks []Pick, left []FixSkip, can bool, err error) {
			lib, err := s.shelf(library)
			if err != nil {
				return nil, nil, false, err
			}
			fixes, left, err := lib.misplaced()
			if lib.seen.fits(fixes) {
				fixes, left = lib.seen.sort(fixes, left)
			}
			for _, fix := range fixes {
				picks = append(picks, fix.Pick)
			}
			return picks, left, s.serving(), err
		},
		do: s.fixFolder,
	}
}

// fixFolder moves one book, if the catalogue and the files are still as shown.
// The catalogue learns it at once: the next book of the run may want into the
// folder this one left, or came to.
func (s *Care) fixFolder(ctx context.Context, lib *tended, run int64, pick Pick) error {
	fixes, left, err := lib.misplaced()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(fixes, func(fix FolderFix) bool { return fix.Pick == pick })
	if i < 0 {
		return stays(pick, nil, left)
	}
	fix := fixes[i]
	now, err := lib.readNow(fix.book)
	if err != nil {
		return err
	}
	var said []model.BookSaid
	for _, track := range now.Tracks {
		said = append(said, books.SaidBy(track))
	}
	if mixed(said) {
		return FixSkip{Why: fixMixed}
	}
	if to, err := lib.placeNow(fix.book, now); err != nil {
		return err
	} else if !model.SameFolder(to, fix.to()) {
		return books.ErrChanged
	}
	var around besides
	if top(fix.Folder) != fix.Folder {
		if around, err = lib.besides(ctx, top(fix.Folder), fix.up); err != nil {
			return err
		}
	}
	if one := lib.obstructed(ctx, fix, around); one.Why != "" {
		return one
	}

	return lib.move(ctx, run, fix)
}

// move carries out what fixFolder made sure of.
func (l *tended) move(ctx context.Context, run int64, fix FolderFix) error {
	held, err := l.held(ctx, fix)
	if err != nil {
		return err
	}
	planned, err := plan.Move(plan.Relocation{Title: fix.Title, From: fix.Folder, To: fix.Want, Held: held, M4B: fix.M4B, Name: fix.Name})
	if err != nil {
		return err
	}
	planned.Run = run
	planned, err = l.Changes.Preview(planned, model.OriginOwner)
	if err == nil {
		err = l.Changes.Apply(planned.ID)
	}
	if errors.Is(err, change.ErrOccupied) {
		return FixSkip{Why: fixFull, Want: fix.Want}
	}
	if err != nil {
		return err
	}
	if err := l.Books.Move(fix.Folder, fix.Want); err != nil {
		slog.Warn("the catalogue learns of a moved book by the next scan", "library", l.Name, "folder", fix.Want, "err", err)
	}
	return nil
}

// held is every file in the folder of a book, with its hash: what the
// catalogue knows of it must be as it was, and no other audio may lie there, as
// that would be another book.
func (l *tended) held(ctx context.Context, fix FolderFix) ([]plan.Held, error) {
	if err := l.asKnown(ctx, fix.book, nil); err != nil {
		return nil, err
	}

	folder := model.Place{Root: model.RootLibrary, Rel: fix.Folder}
	names, err := scan.Every(l.Folders, folder)
	if err != nil {
		return nil, err
	}
	if slices.ContainsFunc(names, func(name string) bool { return !utf8.ValidString(name) }) {
		return nil, FixSkip{Why: fixName}
	}
	return change.Sums(ctx, l.Folders, folder, names)
}

// asKnown says whether the files of a book are as the catalogue has them, and
// no other audio lies in its folder but what theirs says is of other books. nil
// says none is.
//
//	Fog/a.m4b, Fog/new.mp3 ─► changed
func (l *tended) asKnown(ctx context.Context, book model.BookEntry, theirs func(name string) bool) error {
	list, _, err := scan.Tree(ctx, l.Folders, model.Place{Root: model.RootLibrary, Rel: book.Folder})
	if err != nil {
		return err
	}
	known := map[string]bool{}
	for _, file := range book.Files {
		known[file.Name] = true
	}
	var same []model.File
	for _, file := range list {
		other := !scan.Music(file.Name) || model.AppleDouble(file.Name) || theirs != nil && theirs(file.Name)
		if known[file.Name] || !other {
			same = append(same, file)
		}
	}
	if !scan.Same(books.FilesOf(model.WaitingBook{BookEntry: book}), same) {
		return books.ErrChanged
	}
	return nil
}

// mixed says whether files name more than one book.
func mixed(said []model.BookSaid) bool {
	titles, authors := books.Mixed(said)
	return titles || authors
}
