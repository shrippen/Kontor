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
	"unicode/utf8"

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
)

// FixWhy is why a book is left out; the texts are care.why.<why>.
type FixWhy string

const (
	fixUnread  FixWhy = "unread"  // the last scan could not read all of the book
	fixComing  FixWhy = "coming"  // a scan has yet to tell where it belongs
	fixAuthor  FixWhy = "author"  // the tags name none, whatever the folder says
	fixPlace   FixWhy = "place"   // the tags do not tell where it belongs
	fixTaken   FixWhy = "taken"   // that place is another's
	fixTwice   FixWhy = "twice"   // desc.txt and DESC.TXT
	fixLong    FixWhy = "long"    // longer than Kontor reads
	fixUnclear FixWhy = "unclear" // nobody knows what some letters are
	fixChanged FixWhy = "changed" // not what the page showed any more
	fixLink    FixWhy = "link"
	fixOpen    FixWhy = "open"   // a change of the book is not over
	fixFailed  FixWhy = "failed" // see Err
)

// leftOut is the error of a book that is no longer to be put right.
type leftOut FixWhy

func (l leftOut) Error() string { return "left out: " + string(l) }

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
	Wide  bool   // in UTF-16: other programs show no word of it
	file  model.File
	book  model.BookEntry // as the catalogue has it
	want  string          // the folder it belongs into
}

// Texts lists the books whose desc.txt is not in UTF-8, by folder: those that
// can be put right, and the others. The owner wants no book touched that has no
// author or whose place is taken, though its folder stays here. can is false while nothing may change.
func (s *Service) Texts(library string) (fixes []TextFix, left []FixSkip, can bool, err error) {
	lib, err := s.shelf(library)
	if err != nil {
		return nil, nil, false, err
	}
	texts, err := lib.Books.Descriptions()
	if err != nil {
		return nil, nil, false, err
	}
	partial := lib.partial.Load()
	cards, err := lib.Books.Cards()
	if err != nil {
		return nil, nil, false, err
	}
	files, err := lib.Books.Files()
	if err != nil {
		return nil, nil, false, err
	}

	rooms := lib.rooms(cards)
	for i, book := range cards {
		text, there := texts[book.Folder]
		if !there {
			continue
		}
		var found []model.File
		for _, file := range files[book.Folder] {
			if strings.EqualFold(file.Name, model.BookDesc) {
				found = append(found, file)
			}
		}
		why := noFix(book, rooms[i], partial)
		if why == "" {
			why = noText(found, text)
		}
		if why != "" {
			left = append(left, FixSkip{Folder: book.Folder, Why: why})
			continue
		}
		seen := fmt.Sprintf("%q %d %d %s", found[0].Name, found[0].Size, found[0].Changed.UnixNano(), text)
		sum := sha256.Sum256([]byte(seen))
		book.Files = asBook(files[book.Folder])
		fixes = append(fixes, TextFix{Pick: Pick{Folder: book.Folder, Seen: hex.EncodeToString(sum[:8])}, Title: book.Title, Text: text, Wide: wide(found[0], text), file: found[0], book: book, want: rooms[i].want})
	}
	slices.SortFunc(fixes, func(a, b TextFix) int { return strings.Compare(a.Folder, b.Folder) })
	slices.SortFunc(left, func(a, b FixSkip) int { return strings.Compare(a.Folder, b.Folder) })
	return fixes, left, s.in != nil && s.in.Fixes.Serving(), nil
}

// wide tells UTF-16 by the length of the file: two bytes for each letter, where
// the older encoding has one.
func wide(file model.File, text string) bool {
	return file.Size >= int64(2*utf8.RuneCountInString(text))
}

// noFix says why nothing of a book may be put right, or "". While partial,
// nobody knows whose the places are.
func noFix(book model.BookEntry, at room, partial bool) FixWhy {
	switch {
	case partial, book.AuthorFrom == "":
		return fixComing
	case book.Again:
		return fixUnread
	case book.AuthorFrom != model.FromTags:
		return fixAuthor
	case at.want == "":
		return fixPlace
	case at.taken:
		return fixTaken
	}
	return ""
}

// stays says why a picked book is not among those to put right, or "".
func stays(pick Pick, fixes []TextFix, left []FixSkip) FixWhy {
	if slices.ContainsFunc(fixes, func(fix TextFix) bool { return fix.Pick == pick }) {
		return ""
	}
	if i := slices.IndexFunc(left, func(one FixSkip) bool { return one.Folder == pick.Folder }); i >= 0 {
		return left[i].Why
	}
	return fixChanged
}

// noText says why the text of a book is left as it is, or "".
func noText(found []model.File, text string) FixWhy {
	switch {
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
	fixes, left, can, err := s.Texts(library)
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
		if why := stays(pick, fixes, left); why != "" {
			now.Skipped = append(now.Skipped, FixSkip{Folder: pick.Folder, Why: why})
		}
	}
	for _, fix := range fixes {
		if slices.Contains(picks, fix.Pick) {
			todo = append(todo, fix)
		}
	}
	lib := s.shelves[library]
	job := jobs.Job{Kind: askFix, Key: library, Run: func(ctx context.Context) error { s.fixTexts(ctx, lib, todo); return nil }}
	before := lib.fixing.next(now) // before the job may count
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
func (s *Service) fixTexts(ctx context.Context, lib *shelf, fixes []TextFix) {
	for _, fix := range fixes {
		if ctx.Err() != nil {
			return
		}
		// Before the change is stored: it would stay planned for ever.
		if err := lib.Changes.Writable(); err != nil {
			lib.fixing.fail(err)
			return
		}
		err := s.fixText(lib, fix)
		if change.Unwritable(err) {
			lib.fixing.fail(err)
			return
		}
		lib.fixing.count(fix.Folder, err)
	}
}

// fixText saves one desc.txt in UTF-8, if the catalogue and the files are
// still as shown.
func (s *Service) fixText(lib *shelf, fix TextFix) error {
	fixes, left, _, err := s.Texts(lib.Name)
	if err != nil {
		return err
	}
	if why := stays(fix.Pick, fixes, left); why != "" {
		return leftOut(why)
	}
	return lib.saveText(fix)
}

func (l *shelf) saveText(fix TextFix) error {
	folder := model.Place{Root: model.RootLibrary, Rel: fix.Folder}
	_, list, odd, err := scan.Level(l.Folders, folder)
	if err != nil {
		return err
	}
	if slices.Contains(odd, fix.file.Name) {
		return leftOut(fixLink)
	}
	i := slices.IndexFunc(list, func(f model.File) bool { return f.Name == fix.file.Name })
	if i < 0 || !scan.Same([]model.File{fix.file}, list[i:i+1]) {
		return errChanged
	}

	if err := l.sameTags(fix, folder); err != nil {
		return err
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

// sameTags makes sure the tags name an author and the place they did when the
// book was last scanned.
func (l *shelf) sameTags(fix TextFix, folder model.Place) error {
	var audio []model.File
	for _, file := range fix.book.Files {
		if scan.Music(file.Name) {
			audio = append(audio, file.File)
		}
	}
	found, err := scan.Read(l.Folders, folder, audio)
	if err != nil {
		return err
	}
	inOrder(found.Tracks)

	now := described(found)
	now.Narrators = fix.book.Narrators // may be from reader.txt
	if now.Broken == 0 && now.AuthorFrom != model.FromTags {
		return leftOut(fixAuthor)
	}
	if to, err := l.place(now.Tagged().Clean()); now.Broken > 0 || err != nil || path.Dir(to) != fix.want {
		return errChanged
	}
	return nil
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
	mu      sync.Mutex
	now     Fixing
	changes int // of all runs so far
}

func (f *fixing) set(now Fixing) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now = now
}

// next starts the count of a new run. What the last one did is still not in the
// catalogue, if it was not.
func (f *fixing) next(now Fixing) (before Fixing) {
	f.mu.Lock()
	defer f.mu.Unlock()
	now.Stale = f.now.Stale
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
		f.changes++
		f.now.Stale = true
		return
	}
	f.now.Skipped = append(f.now.Skipped, skipped(folder, err))
}

// changed counts the changes of all runs. A scan asks before it looks at the
// folders, and gives the number to read once it is over.
func (f *fixing) changed() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.changes
}

// read notes that a scan has seen that many changes: if there are more, the
// next one has to see them.
func (f *fixing) read(changes int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now.Stale = f.now.Stale && f.changes != changes
}

func skipped(folder string, err error) FixSkip {
	if left, ok := errors.AsType[leftOut](err); ok {
		return FixSkip{Folder: folder, Why: FixWhy(left)}
	}
	for _, known := range []struct {
		err error
		why FixWhy
	}{
		{errChanged, fixChanged}, {change.ErrChanged, fixChanged}, {fs.ErrNotExist, fixChanged}, {scan.ErrUnclear, fixUnclear},
		{scan.ErrLong, fixLong}, {change.ErrUnfinished, fixOpen},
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
