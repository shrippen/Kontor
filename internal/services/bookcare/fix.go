package bookcare

import (
	"context"
	"encoding/json"
	"errors"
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
	"kontor/internal/services/books"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
)

// Many books are put right at once, each by a change of its own:
//
//	catalogue ─► Texts: the list the owner sees ─► AskTexts ─► one job
//	                                                 per book: still as shown? ─► Preview, Apply
//
// The list comes from the catalogue, and for moving also from a look at what lies
// around the books (look.go), which is a job too: no page reads the disk. So the
// run looks at each file again, and leaves out what is not as it was shown.

// askFix is the job for the picked books of a library.
const askFix jobs.Kind = "fix"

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
	fixHolds   FixWhy = "holds"   // others lie in its folder, or it lies among them
	fixSeveral FixWhy = "several" // a finished m4b beside other audio
	fixName    FixWhy = "name"    // not in UTF-8
	fixFull    FixWhy = "full"    // files lie where it would go, of no book
	fixOne     FixWhy = "one"     // the disk takes both folders for one
	fixMixed   FixWhy = "mixed"   // its files name different books
	fixBeside  FixWhy = "beside"  // Beside, files around its folder, may be its
	fixParts   FixWhy = "parts"   // one of many folders of a book
	fixWay     FixWhy = "way"     // Files, a link or a file where a folder of its place would be
	fixShut    FixWhy = "shut"    // Files, folders nobody can look into
	fixOpen    FixWhy = "open"    // a change of the book is not over
	fixFailed  FixWhy = "failed"  // see Err
)

// FixSkip is a book that was or will be left out. As an error it says that the
// book is not to be put right.
type FixSkip struct {
	Folder string
	Why    FixWhy
	Seen   string   // see Pick; "" when no run left it out
	Want   string   // the folder it belongs into, or ""
	By     []string // the books that are in the way there
	Beside []Beside // the files that hold it back
	Files  []string // what is in the way where it belongs, by the paths in the library
	Err    string
	Change int64 // the change that was not taken back, or 0
	Later  int64 // the change to take back before it, or 0
}

func (f FixSkip) Error() string { return "left out: " + string(f.Why) }

// Pick is a book the owner picked, with what the page showed of it.
type Pick struct{ Folder, Seen string }

// TextFix is a book whose desc.txt can be saved in UTF-8.
type TextFix struct {
	Pick
	Title string
	Text  string // as it will be read
	Wide  bool   // in UTF-16: other programs show no word of it
	file  model.File
}

// Texts lists the books whose desc.txt is not in UTF-8, by folder: those that
// can be put right, and the others. Only the text changes, so a book whose folder
// cannot move is among the first (owner, #125). can is false while nothing may
// change.
func (s *Care) Texts(library string) (fixes []TextFix, left []FixSkip, can bool, err error) {
	lib, err := s.shelf(library)
	if err != nil {
		return nil, nil, false, err
	}
	texts, err := lib.Books.Descriptions()
	if err != nil {
		return nil, nil, false, err
	}
	partial := lib.partial()
	cards, files, rooms, err := lib.known()
	if err != nil {
		return nil, nil, false, err
	}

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
		why := noWrite(book, rooms[i], partial)
		if why == "" {
			why = noText(found, text)
		}
		if why != "" {
			left = append(left, FixSkip{Folder: book.Folder, Why: why, Files: rooms[i].inWay(why)})
			continue
		}
		fixes = append(fixes, TextFix{Pick: Pick{Folder: book.Folder, Seen: books.Shown(found, text)}, Title: book.Title, Text: text, Wide: wide(found[0], text), file: found[0]})
	}
	slices.SortFunc(fixes, func(a, b TextFix) int { return strings.Compare(a.Folder, b.Folder) })
	slices.SortFunc(left, func(a, b FixSkip) int { return strings.Compare(a.Folder, b.Folder) })
	return fixes, left, s.serving(), nil
}

// wide tells UTF-16 by the length of the file: two bytes for each letter, where
// the older encoding has one.
func wide(file model.File, text string) bool {
	return file.Size >= int64(2*utf8.RuneCountInString(text))
}

// noWrite says why nothing of a book may be put right, or "". While partial,
// nobody knows whose the places are, nor whether all of the book was read.
func noWrite(book model.BookEntry, at room, partial bool) FixWhy {
	switch {
	case at.shut != nil:
		return fixShut
	case partial, book.AuthorFrom == "":
		return fixComing
	case book.Again && books.BadName(book):
		return fixName // that is why it cannot be read
	case book.Again:
		return fixUnread
	}
	return ""
}

// noFix says why the folder of a book may not move, or "".
func noFix(book model.BookEntry, at room, partial bool) FixWhy {
	switch why := noWrite(book, at, partial); {
	case why != "":
		return why
	case book.AuthorFrom != model.FromTags:
		return fixAuthor
	case at.want == "":
		return fixPlace
	case at.taken:
		return fixTaken
	}
	return ""
}

// inWay names the shut folders, if they are why.
func (r room) inWay(why FixWhy) []string {
	if why != fixShut {
		return nil
	}
	return r.shut
}

// stays says why a picked book is not among those to put right, or nil.
func stays(pick Pick, offered []Pick, left []FixSkip) error {
	if slices.Contains(offered, pick) {
		return nil
	}
	if i := slices.IndexFunc(left, func(one FixSkip) bool { return one.Folder == pick.Folder }); i >= 0 {
		return left[i]
	}
	return FixSkip{Why: fixChanged}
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

// repair is one way to put books right: what it offers now, and what it does
// to a book it still offers.
type repair struct {
	kind   model.HintKind
	offers func(library string) (picks []Pick, left []FixSkip, can bool, err error)
	do     func(ctx context.Context, lib *tended, run int64, pick Pick) error
}

// task is what a run does to one book, or one original; change is the one it
// takes back, or 0. lib is its library, set where a run spans them.
type task struct {
	lib    *tended
	pick   Pick
	change int64
	do     func(ctx context.Context) error
}

// AskTexts queues saving the desc.txt of the picked books in UTF-8. What the
// page showed of a book counts: is it another by now, the book is left out.
func (s *Care) AskTexts(library string, picks []Pick) error {
	return s.askFixes(library, picks, s.texts())
}

func (s *Care) texts() repair {
	return repair{
		kind: model.BookHintDesc,
		offers: func(library string) (picks []Pick, left []FixSkip, can bool, err error) {
			fixes, left, can, err := s.Texts(library)
			for _, fix := range fixes {
				picks = append(picks, fix.Pick)
			}
			return picks, left, can, err
		},
		do: s.fixText,
	}
}

func (s *Care) askFixes(library string, picks []Pick, how repair) error {
	defer s.books.HoldTurn()()
	offered, left, can, err := how.offers(library)
	switch {
	case err != nil:
		return err
	case !can:
		return books.ErrReadOnly
	case len(picks) == 0:
		return ErrNonePicked
	}
	if err := s.fixable(library); err != nil {
		return err
	}
	lib := s.tended[library]
	run, err := s.fixNumber()
	if err != nil {
		return err
	}

	picks = slices.Compact(slices.SortedFunc(slices.Values(picks), func(a, b Pick) int { return strings.Compare(a.Folder+a.Seen, b.Folder+b.Seen) }))
	now := Fixing{Kind: how.kind, Total: len(picks), Run: run}
	kept, out := keptRun{Kind: how.kind, Run: run}, []keptPick{}
	for _, pick := range picks {
		one := keptPick{Folder: []byte(pick.Folder), Seen: pick.Seen}
		if err := stays(pick, offered, left); err != nil {
			now.skip(pick, err)
			out = append(out, one)
			continue
		}
		kept.Picks = append(kept.Picks, one)
	}

	tasks := s.tasksOf(lib, kept)
	kept.Picks = append(kept.Picks, out...) // looked at again after a restart
	return s.start(lib, now, kept, tasks)
}

// fixable says why no run of a library may start now, or nil.
func (s *Care) fixable(library string) error {
	if !s.serving() {
		return books.ErrReadOnly
	}
	if s.busy(library) {
		return books.ErrNotNow // pressed twice, or in another window
	}
	return nil
}

// start queues a run, whose count begins with now; a restart makes it from kept.
func (s *Care) start(lib *tended, now Fixing, kept keptRun, tasks []task) error {
	data, err := json.Marshal(kept)
	if err != nil {
		return err
	}
	job := jobs.Job{Kind: askFix, Key: lib.Name, Data: data, Run: s.fixRun(lib, tasks)}
	before := lib.fixing.next(now) // before the job may count
	fixes, _ := s.books.Queues()
	if err := fixes.Add(job); err != nil {
		lib.fixing.set(before)
		return err
	}
	return nil
}

// fixRun is the job of a run in one library. Cut short by the end of the program
// it says so, and is kept.
func (s *Care) fixRun(lib *tended, tasks []task) func(context.Context) error {
	return func(ctx context.Context) error {
		lib.begun.Store(true)
		defer lib.begun.Store(false)
		lib.fixAll(ctx, tasks)
		s.lookAfter(lib)
		return ctx.Err()
	}
}

// StopFix ends the run of a library after the book it is at.
func (s *Care) StopFix(library string) {
	if fixes, _ := s.books.Queues(); fixes != nil {
		fixes.Stop(askFix, library)
	}
}

// awaitWhole returns once no scan goes on that has yet to read a folder: until
// then every book would be left out as coming. The runs of the other libraries
// wait too, as all share a queue; "stop" ends it.
func (s *Care) awaitWhole(ctx context.Context, lib *tended) error {
	if !lib.partial() {
		return nil
	}
	for lib.partial() {
		now, err := s.books.Progress(lib.Name)
		if err != nil {
			return err
		}
		if !now.Running {
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(books.FixPause):
		}
	}
	// It may have changed while the run waited.
	if err := lib.Changes.Writable(); err != nil {
		return books.EndsRun{Err: err}
	}
	return nil
}

// fixAll is the job of a run in one library.
func (l *tended) fixAll(ctx context.Context, tasks []task) {
	l.fixing.all(ctx, func(task) *tended { return l }, tasks)
}

// all is the job of a run; of says in which library a task is. What fails for
// one does not hold up the others, unless it ends the run: then nothing of the
// library can be changed.
func (f *fixing) all(ctx context.Context, of func(task) *tended, tasks []task) {
	for _, one := range tasks {
		if ctx.Err() != nil {
			return
		}
		// Before the change is stored: it would stay planned for ever.
		if err := of(one).Changes.Writable(); err != nil {
			f.fail(err)
			return
		}
		err := one.do(ctx)
		if ctx.Err() != nil && errors.Is(err, ctx.Err()) {
			return // stopped before anything was done to it
		}
		if _, ends := errors.AsType[books.EndsRun](err); ends || change.Unwritable(err) {
			f.fail(err)
			return
		}
		f.count(one, err)
	}
}

// fixText saves one desc.txt in UTF-8, if the catalogue and the files are
// still as shown.
func (s *Care) fixText(_ context.Context, lib *tended, run int64, pick Pick) error {
	fixes, left, _, err := s.Texts(lib.Name)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(fixes, func(fix TextFix) bool { return fix.Pick == pick })
	if i < 0 {
		return stays(pick, nil, left)
	}
	return lib.saveText(fixes[i], run)
}

func (l *tended) saveText(fix TextFix, run int64) error {
	folder := model.Place{Root: model.RootLibrary, Rel: fix.Folder}
	_, list, odd, err := scan.Level(l.Folders, folder)
	if err != nil {
		return err
	}
	if slices.Contains(odd, fix.file.Name) {
		return FixSkip{Why: fixLink}
	}
	i := slices.IndexFunc(list, func(f model.File) bool { return f.Name == fix.file.Name })
	if i < 0 || !scan.Same([]model.File{fix.file}, list[i:i+1]) {
		return books.ErrChanged
	}

	file := path.Join(fix.Folder, fix.file.Name)
	text, sum, err := scan.Whole(l.Folders, model.Place{Root: model.RootLibrary, Rel: file})
	if err != nil {
		return err
	}
	if scan.Shown(text) != fix.Text {
		return books.ErrChanged
	}
	planned := plan.Rewrite(fix.Title, file, sum, text, time.Now())
	planned.Run = run
	if planned, err = l.Changes.Preview(planned, model.OriginOwner); err != nil {
		return err
	}
	return l.Changes.Apply(planned.ID)
}

// readNow reads the tags the files of a book have now.
func (l *tended) readNow(book model.BookEntry) (model.Folder, error) {
	var audio []model.File
	for _, file := range book.Files {
		if scan.Music(file.Name) {
			audio = append(audio, file.File)
		}
	}
	found, err := scan.Read(l.Folders, model.Place{Root: model.RootLibrary, Rel: book.Folder}, audio)
	books.InOrder(found.Tracks)
	return found, err
}

// placeNow is where the m4b of a book belongs by the tags readNow found. They
// must be readable, as they were at the last scan, and name an author.
func (l *tended) placeNow(book model.BookEntry, found model.Folder) (string, error) {
	now := books.Described(found)
	now.Narrators = book.Narrators // may be from reader.txt
	if now.Broken > 0 {
		return "", books.ErrChanged
	}
	if now.AuthorFrom != model.FromTags {
		return "", FixSkip{Why: fixAuthor}
	}
	to, err := l.Place(now.Tagged().Clean())
	if err != nil {
		return "", books.ErrChanged
	}
	return to, nil
}

// Fixing is how far the last run of a library is, and what became of it. The
// history has its changes; this is gone after a restart.
type Fixing struct {
	Kind    model.HintKind // the finding it puts right
	Running bool
	Total   int // books picked
	Done    int // of them, those put right
	Skipped []FixSkip
	Err     string // why the run ended early, or ""
	Stale   bool   // the catalogue does not know yet what was done
	Run     int64  // the number its changes have, or those it takes back
	Back    bool   // it takes changes back
	GaveUp  bool   // the run was given up after restarts
}

func (f *Fixing) skip(pick Pick, err error) {
	one := skipped(pick.Folder, err)
	one.Seen = pick.Seen
	f.Skipped = append(f.Skipped, one)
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

func (f *fixing) count(of task, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err == nil {
		f.now.Done++
		f.changes++
		f.now.Stale = true
		return
	}
	skip := skipped(of.pick.Folder, err)
	skip.Seen, skip.Change = of.pick.Seen, of.change
	f.now.Skipped = append(f.now.Skipped, skip)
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
	if left, ok := errors.AsType[FixSkip](err); ok {
		left.Folder = folder
		return left
	}
	for _, known := range []struct {
		err error
		why FixWhy
	}{
		{scan.ErrOdd, fixLink}, {books.ErrChanged, fixChanged}, {change.ErrChanged, fixChanged}, {fs.ErrNotExist, fixChanged}, {scan.ErrUnclear, fixUnclear},
		{scan.ErrLong, fixLong}, {change.ErrUnfinished, fixOpen}, {change.ErrOccupied, fixFull}, {change.ErrOneFolder, fixOne},
	} {
		if errors.Is(err, known.err) {
			return FixSkip{Folder: folder, Why: known.why}
		}
	}
	return FixSkip{Folder: folder, Why: fixFailed, Err: err.Error()}
}

// Fixing says how far the last run of a library is.
func (s *Care) Fixing(library string) (Fixing, error) {
	lib, err := s.shelf(library)
	fixes, _ := s.books.Queues()
	if err != nil || fixes == nil {
		return Fixing{}, err
	}
	running := fixes.Busy(askFix, library) // first: a run that ends now has counted all
	lib.fixing.mu.Lock()
	defer lib.fixing.mu.Unlock()
	out := lib.fixing.now
	out.Running, out.Skipped = running, slices.Clone(out.Skipped)
	out.GaveUp = books.GivenUp(fixes, askFix, library) != nil
	return out, nil
}

// AwaitFix returns once no run of the library goes on, or ctx ends: a scan
// after each of its books would look at every folder again and again, and keep
// the run waiting meanwhile.
//
// Who may wait for whom, never the other way round:
//
//	run over originals ─► scan of a library ─► run of books that has begun
//
// A run that has begun waits for a scan that goes on (awaitWhole), which is past
// this and waits for no run.
//
// One of books that has not begun may wait behind that run in their queue, so
// no scan waits for it then.
func (s *Care) AwaitFix(ctx context.Context, library string) {
	lib := s.tended[library]
	for s.busy(library) && !s.books.Awaiting() && (lib.begun.Load() || !s.retiringAll()) {
		select {
		case <-ctx.Done():
			return
		case <-time.After(books.FixPause):
		}
	}
}
