package bookcare

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/services/books"
	"kontor/internal/services/jobs"
)

// What lies around the books that are to move is no business of the catalogue, and
// no page may wait for the disk. So a job looks, and the page shows what it saw:
//
//	scan, run, page without an answer, owner ─► askLook ─► seen ─► Folders
//
// It is kept in memory. A run looks again at what is around each of its books.

// askLook is the job for a library.
const askLook jobs.Kind = "look"

// lookFresh is how long a page trusts a look: files come and go without Kontor.
const lookFresh = 10 * time.Minute

// looked is what the last look at a library saw.
type looked struct {
	mu   sync.Mutex
	of   string             // the books it was for, see lookFor; "" before the first
	at   time.Time          // when it was over
	left map[string]FixSkip // what holds a book back, by its folder
}

// lookFor stands for the books of a library and where those that can move go: a
// look for others tells nothing.
func lookFor(fixes []FolderFix) string {
	if len(fixes) == 0 {
		return ""
	}
	all := slices.Sorted(maps.Keys(fixes[0].up.books))
	for _, fix := range fixes {
		all = append(all, fix.Folder, fix.Want)
	}
	return books.Shown(nil, all...)
}

// fits says whether the look was for these books, however long ago.
func (s *looked) fits(fixes []FolderFix) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.of != "" && s.of == lookFor(fixes)
}

// sort moves the books the look found something about to those that are left out.
func (s *looked) sort(fixes []FolderFix, left []FixSkip) ([]FolderFix, []FixSkip) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fixes = slices.DeleteFunc(fixes, func(fix FolderFix) bool {
		one, held := s.left[fix.Folder]
		if held {
			left = append(left, one)
		}
		return held
	})
	slices.SortFunc(left, func(a, b FixSkip) int { return strings.Compare(a.Folder, b.Folder) })
	return fixes, left
}

// looking says whether a page has to wait for a look at these books, and asks for
// one if there is none. A look that failed is not tried again by itself.
func (s *Care) looking(lib *tended, fixes []FolderFix) (bool, error) {
	_, looks := s.books.Queues()
	if looks.Busy(askLook, lib.Name) {
		return true, nil
	}
	if err := looks.Err(askLook, lib.Name); err != nil {
		return false, err
	}
	lib.seen.mu.Lock()
	old := time.Since(lib.seen.at) > lookFresh
	lib.seen.mu.Unlock()
	if !old && lib.seen.fits(fixes) {
		return false, nil
	}
	err := s.lookAt(lib)
	return err == nil, err
}

// Look looks again, as the owner has tidied up.
func (s *Care) Look(library string) error {
	lib, err := s.shelf(library)
	if _, looks := s.books.Queues(); err != nil || looks == nil {
		return err
	}
	return s.lookAt(lib)
}

// Looking says whether a look goes on, or why the last one failed.
func (s *Care) Looking(library string) (bool, error) {
	_, looks := s.books.Queues()
	if looks == nil {
		return false, nil
	}
	return looks.Busy(askLook, library), looks.Err(askLook, library)
}

// lookAfter looks once a scan or a run is over, if anybody does the looks: a
// command does not.
func (s *Care) lookAfter(lib *tended) {
	if _, looks := s.books.Queues(); looks != nil && looks.Serving() {
		_ = s.lookAt(lib) // else the page asks
	}
}

// lookAt queues a look. One that goes on may have passed by what is new, and ends.
func (s *Care) lookAt(lib *tended) error {
	_, looks := s.books.Queues()
	looks.Stop(askLook, lib.Name)
	return looks.Add(jobs.Job{Kind: askLook, Key: lib.Name, Run: lib.lookAround})
}

// lookAround is the job behind lookAt. It reads names alone. It fails only if the
// library itself cannot be read: all else is told of the book it is about.
func (l *tended) lookAround(ctx context.Context) error {
	fixes, _, err := l.misplaced()
	if err != nil {
		return err
	}
	of, found := lookFor(fixes), map[string]FixSkip{}
	var around besides
	if len(fixes) > 0 {
		if around, err = l.besides(ctx, ".", fixes[0].up); err != nil {
			return err
		}
	}
	for _, fix := range fixes {
		if one := l.obstructed(ctx, fix, around); one.Why != "" {
			found[fix.Folder] = one
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}

	l.seen.mu.Lock()
	defer l.seen.mu.Unlock()
	l.seen.of, l.seen.at, l.seen.left = of, time.Now(), found
	return nil
}

// obstructed says why a book cannot be moved as the disk is now, or nothing. List
// and run both ask it.
func (l *tended) obstructed(ctx context.Context, fix FolderFix, around besides) FixSkip {
	if one := around.holds(fix); one.Why != "" {
		return one
	}
	return l.landing(ctx, fix)
}

// landing says why a book cannot go to its folder as that is now, or nothing: by
// the measure of the change that moves it. What keeps Kontor from telling is a
// reason too, and holds up no other book.
func (l *tended) landing(ctx context.Context, fix FolderFix) FixSkip {
	from, to := model.Place{Root: model.RootLibrary, Rel: fix.Folder}, model.Place{Root: model.RootLibrary, Rel: fix.Want}
	out := FixSkip{Folder: fix.Folder, Want: fix.Want}
	fail := func(why FixWhy, files ...string) FixSkip {
		out.Why, out.Files = why, files
		return out
	}
	if name, err := scan.Obstacle(l.Folders, to); err != nil {
		return fail(fixShut, name)
	} else if name != "" {
		return fail(fixWay, name)
	}
	one, err := scan.Within(l.Folders, from, to)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return fail(fixChanged)
	case err != nil:
		return skipped(fix.Folder, err)
	case one:
		return fail(fixOne)
	}

	names, shut, err := scan.Outside(ctx, l.Folders, to, func(folder string) bool { return folder == fix.Folder })
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return FixSkip{}
	case err != nil:
		return fail(fixShut, fix.Want)
	case len(shut) > 0:
		return fail(fixShut, shut...)
	case len(names) > 0:
		return fail(fixFull, names...)
	}
	return FixSkip{}
}

// ways are the books by their places, to tell which one is in the way of another.
type ways struct {
	spots []spot
	at    map[string][]int // the books that lie or belong right there
	below map[string][]int // and those somewhere in it; both the first two of them
}

func waysOf(cards []model.BookEntry, rooms []room) ways {
	out := ways{at: map[string][]int{}, below: map[string][]int{}}
	note := func(in map[string][]int, place string, i int) {
		if list := in[place]; len(list) < 2 && !slices.Contains(list, i) {
			in[place] = append(list, i)
		}
	}
	for i, book := range cards {
		one := spot{folder: book.Folder, want: rooms[i].want}
		out.spots = append(out.spots, one)
		for _, place := range one.places() {
			note(out.at, place, i)
			for up := range books.Above(place) {
				note(out.below, up, i)
			}
		}
	}
	return out
}

// of names a book that has the place of the i-th one, see taken.
func (w ways) of(i int) []string {
	want := model.AnyCaseForm(w.spots[i].want)
	lists := [][]int{w.at[want], w.below[want]}
	for up := range books.Above(want) {
		lists = append(lists, w.at[up])
	}
	for _, other := range slices.Concat(lists...) {
		if other != i {
			return []string{w.spots[other].folder}
		}
	}
	return nil
}

// Holds says whether the book lies in the very folder it is to go to, beside the
// files that are in the way: what the owner clears there must not be the book.
func (f FixSkip) Holds() bool { return f.Why == fixFull && model.LiesBelow(f.Folder, f.Want) }

// LeftOver are the books left out for one reason.
type LeftOver struct {
	Why   FixWhy
	Books []FixSkip
}

// LeftOvers gathers books by why they are left out, so that a page gives each advice
// once. Those that files hold back are with Holdups.
func LeftOvers(left []FixSkip) (out []LeftOver) {
	for _, one := range left {
		if one.Beside != nil {
			continue
		}
		i := slices.IndexFunc(out, func(r LeftOver) bool { return r.Why == one.Why })
		if i < 0 {
			i, out = len(out), append(out, LeftOver{Why: one.Why})
		}
		out[i].Books = append(out[i].Books, one)
	}
	return out
}

// Late are the books the last run left out for what only a run sees, such as files
// that name different books. A list does not know it, and offers them again.
func (f Fixing) Late(offered []Pick) (out []FixSkip) {
	for _, one := range f.Skipped {
		known := slices.Contains([]FixWhy{fixBeside, fixFull, fixOne, fixWay, fixShut}, one.Why) // the look sees these
		if !known && slices.Contains(offered, Pick{Folder: one.Folder, Seen: one.Seen}) {
			out = append(out, one)
		}
	}
	return out
}
