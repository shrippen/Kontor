package books

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"kontor/internal/files/scan"
	"kontor/internal/model"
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
	mu    sync.Mutex
	of    string // the books it was for, see lookFor; "" before the first
	at    time.Time
	files besides
	full  map[string]FixWhy // by folder of the book: what is wrong with its place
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
	return shown(nil, all...)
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
		one := FixSkip{Folder: fix.Folder, Want: fix.Want, Why: s.full[fix.Folder], Beside: s.files.of(fix)}
		if one.Beside != nil {
			one.Why = fixBeside
		}
		if one.Why != "" {
			left = append(left, one)
		}
		return one.Why != ""
	})
	slices.SortFunc(left, func(a, b FixSkip) int { return strings.Compare(a.Folder, b.Folder) })
	return fixes, left
}

// looking says whether a page has to wait for a look at these books, and asks for
// one if there is none. A look that failed is not tried again by itself.
func (s *Service) looking(lib *shelf, fixes []FolderFix) (bool, error) {
	if s.in.Looks.Busy(askLook, lib.Name) {
		return true, nil
	}
	if err := s.in.Looks.Err(askLook, lib.Name); err != nil {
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
func (s *Service) Look(library string) error {
	lib, err := s.shelf(library)
	if err != nil || s.in == nil {
		return err
	}
	return s.lookAt(lib)
}

// Looking says whether a look goes on, or why the last one failed.
func (s *Service) Looking(library string) (bool, error) {
	if s.in == nil {
		return false, nil
	}
	return s.in.Looks.Busy(askLook, library), s.in.Looks.Err(askLook, library)
}

// lookAfter looks once a scan or a run is over, if anybody does the looks: a
// command does not.
func (s *Service) lookAfter(lib *shelf) {
	if s.in != nil && s.in.Looks.Serving() {
		_ = s.lookAt(lib) // else the page asks
	}
}

// lookAt queues a look. One that goes on may have passed by what is new, and ends.
func (s *Service) lookAt(lib *shelf) error {
	s.in.Looks.Stop(askLook, lib.Name)
	return s.in.Looks.Add(jobs.Job{Kind: askLook, Key: lib.Name, Run: lib.lookAround})
}

// lookAround is the job behind lookAt. It reads names alone.
func (l *shelf) lookAround(ctx context.Context) error {
	fixes, _, err := l.misplaced()
	if err != nil {
		return err
	}
	of, at, files, full := lookFor(fixes), time.Now(), besides{}, map[string]FixWhy{}
	if len(fixes) > 0 {
		if files, err = l.besides(ctx, ".", fixes[0].up); err != nil {
			return err
		}
	}
	for _, fix := range fixes {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if full[fix.Folder], err = l.landing(fix); err != nil {
			return err
		}
	}

	l.seen.mu.Lock()
	defer l.seen.mu.Unlock()
	l.seen.of, l.seen.at, l.seen.files, l.seen.full = of, at, files, full
	return nil
}

// landing says what is wrong with the folder a book is to go to, by the measure of
// the change that moves it, or "".
func (l *shelf) landing(fix FolderFix) (FixWhy, error) {
	from, to := model.Place{Root: model.RootLibrary, Rel: fix.Folder}, model.Place{Root: model.RootLibrary, Rel: fix.Want}
	one, err := scan.Within(l.Folders, from, to)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil // gone since the scan: the run says so
	}
	if err != nil {
		return "", err
	}
	if one {
		return fixOne, nil
	}

	names, err := scan.Every(l.Folders, to)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	others := slices.ContainsFunc(names, func(name string) bool { return !inside(fix.Folder, path.Join(fix.Want, name)) })
	if err != nil || others {
		return fixFull, nil // what cannot be read is there
	}
	return "", nil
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
			for up := range above(place) {
				note(out.below, up, i)
			}
		}
	}
	return out
}

// of is the folder of a book that has the place of the i-th one, see taken.
func (w ways) of(i int) string {
	want := oneName(w.spots[i].want)
	lists := [][]int{w.at[want], w.below[want]}
	for up := range above(want) {
		lists = append(lists, w.at[up])
	}
	for _, other := range slices.Concat(lists...) {
		if other != i {
			return w.spots[other].folder
		}
	}
	return ""
}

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
		known := one.Why == fixBeside || one.Why == fixFull || one.Why == fixOne // the look sees these
		if !known && slices.Contains(offered, Pick{Folder: one.Folder, Seen: one.Seen}) {
			out = append(out, one)
		}
	}
	return out
}
