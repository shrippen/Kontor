package books

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
)

// Many books are put right at once, each by a change of its own:
//
//	catalogue ─► Texts: the list the owner sees ─► AskTexts ─► one job
//	                                                 per book: still as shown? ─► Preview, Apply
//
// The list comes from the catalogue, as a page waits for no disk. So the job
// looks at each file again, and leaves out what is not as it was shown.

// askFix is the job for the picked books of a library.
const askFix jobs.Kind = "fix"

// fixPause is how often AwaitFix looks.
const fixPause = 500 * time.Millisecond

var (
	// ErrNonePicked means no book was picked.
	ErrNonePicked = errors.New("no book was picked")
	errLink       = errors.New("a link, not a file")
)

// FixWhy is why a book is left out; the texts are care.why.<why>.
type FixWhy string

const (
	fixUnread  FixWhy = "unread"  // the last scan could not read all of the book
	fixTwice   FixWhy = "twice"   // desc.txt and DESC.TXT
	fixLong    FixWhy = "long"    // longer than Kontor reads
	fixUnclear FixWhy = "unclear" // nobody knows what some letters are
	fixChanged FixWhy = "changed" // not what the page showed any more
	fixLink    FixWhy = "link"
	fixOpen    FixWhy = "open"   // a change of the book is not over
	fixFailed  FixWhy = "failed" // see Err
)

// FixSkip is a book that was or will be left out.
type FixSkip struct {
	Folder string
	Why    FixWhy
	Err    string
}

// Pick is a book the owner picked, with what the page showed of it.
type Pick struct{ Folder, Seen string }

// TextFix is a book whose desc.txt can be saved in UTF-8.
type TextFix struct {
	Pick
	Title string
	Text  string // as it will be read
	file  model.File
}

// Texts lists the books whose desc.txt is not in UTF-8, by folder: those that
// can be put right, and the others. can is false while nothing may change.
func (s *Service) Texts(library string) (fixes []TextFix, left []FixSkip, can bool, err error) {
	lib, err := s.shelf(library)
	if err != nil {
		return nil, nil, false, err
	}
	texts, err := lib.Books.Descriptions()
	if err != nil {
		return nil, nil, false, err
	}
	cards, err := lib.Books.Cards()
	if err != nil {
		return nil, nil, false, err
	}
	files, err := lib.Books.Files()
	if err != nil {
		return nil, nil, false, err
	}

	for _, book := range cards {
		text, there := texts[book.Folder]
		if !there {
			continue
		}
		found := slices.DeleteFunc(files[book.Folder], func(f model.File) bool { return !strings.EqualFold(f.Name, model.BookDesc) })
		if why := noText(book, found, text); why != "" {
			left = append(left, FixSkip{Folder: book.Folder, Why: why})
			continue
		}
		seen := fmt.Sprintf("%q %d %d %s", found[0].Name, found[0].Size, found[0].Changed.UnixNano(), text)
		sum := sha256.Sum256([]byte(seen))
		fixes = append(fixes, TextFix{Pick: Pick{Folder: book.Folder, Seen: hex.EncodeToString(sum[:8])}, Title: book.Title, Text: text, file: found[0]})
	}
	slices.SortFunc(fixes, func(a, b TextFix) int { return strings.Compare(a.Folder, b.Folder) })
	slices.SortFunc(left, func(a, b FixSkip) int { return strings.Compare(a.Folder, b.Folder) })
	return fixes, left, s.in != nil && s.in.Fixes.Serving(), nil
}

// noText says why the text of a book is left as it is, or "".
func noText(book model.BookEntry, found []model.File, text string) FixWhy {
	switch {
	case book.Again:
		return fixUnread
	case len(found) != 1:
		return fixTwice
	case found[0].Size > scan.MaxText:
		return fixLong
	case !scan.Clear(text):
		return fixUnclear
	}
	return ""
}

// AskTexts queues saving the desc.txt of the picked books in UTF-8. What the
// page showed of a book counts: is it another by now, the book is left out.
func (s *Service) AskTexts(library string, picks []Pick) error {
	s.turn.Lock()
	defer s.turn.Unlock()
	fixes, _, can, err := s.Texts(library)
	switch {
	case err != nil:
		return err
	case !can:
		return ErrReadOnly
	case len(picks) == 0:
		return ErrNonePicked
	case s.in.Fixes.Busy(askFix, library):
		return ErrNotNow // pressed twice, or in another window
	}

	picks = slices.Compact(slices.SortedFunc(slices.Values(picks), func(a, b Pick) int { return strings.Compare(a.Folder+a.Seen, b.Folder+b.Seen) }))
	now, todo := Fixing{Total: len(picks)}, []TextFix{}
	for _, pick := range picks {
		i := slices.IndexFunc(fixes, func(fix TextFix) bool { return fix.Pick == pick })
		if i < 0 {
			now.Skipped = append(now.Skipped, FixSkip{Folder: pick.Folder, Why: fixChanged})
			continue
		}
		todo = append(todo, fixes[i])
	}
	lib := s.shelves[library]
	job := jobs.Job{Kind: askFix, Key: library, Run: func(ctx context.Context) error { lib.fixTexts(ctx, todo); return nil }}
	before := lib.fixing.set(now) // before the job may count
	if err := s.in.Fixes.Add(job); err != nil {
		lib.fixing.set(before)
		return err
	}
	return nil
}

// StopFix ends the run of a library after the book it is at.
func (s *Service) StopFix(library string) {
	if s.in != nil {
		s.in.Fixes.Stop(askFix, library)
	}
}

// fixTexts is the job behind AskTexts. What fails for one book does not hold
// up the others, unless no book of the library can be changed.
func (l *shelf) fixTexts(ctx context.Context, fixes []TextFix) {
	for _, fix := range fixes {
		if ctx.Err() != nil {
			return
		}
		err := l.fixText(fix)
		if change.Unwritable(err) {
			l.fixing.fail(err)
			return
		}
		l.fixing.count(fix.Folder, err)
	}
}

// fixText saves one desc.txt in UTF-8, if it is still the one shown.
func (l *shelf) fixText(fix TextFix) error {
	folder := model.Place{Root: model.RootLibrary, Rel: fix.Folder}
	_, list, odd, err := scan.Level(l.Folders, folder)
	if err != nil {
		return err
	}
	if slices.Contains(odd, fix.file.Name) {
		return errLink
	}
	i := slices.IndexFunc(list, func(f model.File) bool { return f.Name == fix.file.Name })
	if i < 0 || !scan.Same([]model.File{fix.file}, list[i:i+1]) {
		return errChanged
	}

	file := path.Join(fix.Folder, fix.file.Name)
	text, sum, err := scan.Whole(l.Folders, model.Place{Root: model.RootLibrary, Rel: file})
	if err != nil {
		return err
	}
	if scan.Shown(text) != fix.Text {
		return errChanged
	}
	planned, err := l.Changes.Preview(plan.Rewrite(fix.Title, file, sum, text, time.Now()), model.OriginOwner)
	if err != nil {
		return err
	}
	return l.Changes.Apply(planned.ID)
}

// Fixing is how far the last run of a library is, and what became of it. The
// history has its changes; this is gone after a restart.
type Fixing struct {
	Running bool
	Total   int // books picked
	Done    int // of them, those put right
	Skipped []FixSkip
	Err     string // why the run ended early, or ""
	Stale   bool   // the catalogue does not know yet what was done
}

// Seen counts the books the run is through with.
func (f Fixing) Seen() int { return f.Done + len(f.Skipped) }

// fixing is the Fixing a run writes and pages read at once.
type fixing struct {
	mu  sync.Mutex
	now Fixing
}

func (f *fixing) set(now Fixing) (before Fixing) {
	f.mu.Lock()
	defer f.mu.Unlock()
	before, f.now = f.now, now
	return before
}

func (f *fixing) fail(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now.Err = err.Error()
}

func (f *fixing) count(folder string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err == nil {
		f.now.Done++
		f.now.Stale = true
		return
	}
	f.now.Skipped = append(f.now.Skipped, skipped(folder, err))
}

// read notes that a scan has seen what was done.
func (f *fixing) read() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now.Stale = false
}

func skipped(folder string, err error) FixSkip {
	for _, known := range []struct {
		err error
		why FixWhy
	}{
		{errChanged, fixChanged}, {change.ErrChanged, fixChanged}, {fs.ErrNotExist, fixChanged}, {scan.ErrUnclear, fixUnclear},
		{scan.ErrLong, fixLong}, {errLink, fixLink}, {change.ErrUnfinished, fixOpen},
	} {
		if errors.Is(err, known.err) {
			return FixSkip{Folder: folder, Why: known.why}
		}
	}
	return FixSkip{Folder: folder, Why: fixFailed, Err: err.Error()}
}

// Fixing says how far the last run of a library is.
func (s *Service) Fixing(library string) (Fixing, error) {
	lib, err := s.shelf(library)
	if err != nil || s.in == nil {
		return Fixing{}, err
	}
	running := s.in.Fixes.Busy(askFix, library) // first: a run that ends now has counted all
	lib.fixing.mu.Lock()
	defer lib.fixing.mu.Unlock()
	out := lib.fixing.now
	out.Running, out.Skipped = running, slices.Clone(out.Skipped)
	return out, nil
}

// AwaitFix returns once no run of the library goes on, or ctx ends: a scan
// after each of its books would look at every folder again and again, and keep
// the run waiting meanwhile.
func (s *Service) AwaitFix(ctx context.Context, library string) {
	for s.in != nil && s.in.Fixes.Busy(askFix, library) {
		select {
		case <-ctx.Done():
			return
		case <-time.After(fixPause):
		}
	}
}
