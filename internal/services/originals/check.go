package originals

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"
	"time"

	"kontor/internal/files"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/services/books"
	"kontor/internal/services/jobs"
)

// Before an original may go, it and its m4b are decoded to their ends and their
// lengths compared: a head may promise sound that is not there.
//
//	AskOriginals ─► scan backup ─► per original that is sure, or only unsure
//	for its estimated lengths:
//	  all read? no: wait, and order the scan of a library a change ended in
//	  disk as catalogued? ─► decode all of it ─► match again ─► decode the m4b
//	  ─► disk still as before? ─► store (else it does not count, and the run
//	  names it)
//
// A check is kept until a file of either side changes; whether it still holds
// is told when it is read, see checkOf. So a run that was stopped goes on with
// what has none. "Unreadable" may have been the disk, so each run tries those
// again.

// askCheck is the job that checks the originals.
const askCheck jobs.Kind = "originals"

var (
	// ErrNoDecoder means that nothing can be checked: ffmpeg is missing.
	ErrNoDecoder = errors.New("originals cannot be checked: ffmpeg is missing")
	// errUnsettled means that nothing can be sure as long as not all is read.
	errUnsettled = errors.New("nothing can be checked while not all is read")
	// errRaw means that the disk does not give the bytes of a file, as with a
	// bad sector.
	errRaw = errors.New("the file cannot be read")
	// errMoved means that an original or its book is not what the run began with.
	errMoved = errors.New("changed while the check ran")
	// errNoBooks means that a library lost all it had, as a disk not mounted.
	errNoBooks = errors.New("the library is empty; is it mounted?")
)

// Decoder decodes the sound of a file to its end and tells how long it lasts,
// 0 if it cannot; it is the driver of ffmpeg.
type Decoder interface {
	Decode(ctx context.Context, file string) (time.Duration, error)
}

// CheckState is how far an original is checked.
type CheckState string

const (
	CheckNone   CheckState = "unchecked"
	CheckGood   CheckState = "good"
	CheckFailed CheckState = "failed"
	CheckStale  CheckState = "stale" // checked, but something has changed since
)

// MayGo says whether an original may be offered to be moved to the trash: the
// one rule for that.
func (m Match) MayGo() bool { return m.Kind == MatchSure && m.Check == CheckGood }

// UseDecoder has originals checked, in a queue of their own. program nil:
// ffmpeg is missing, and the queue only reads backup.
func (s *Service) UseDecoder(program Decoder, queue *jobs.Queue) {
	if s.backup != nil {
		s.backup.decoder, s.backup.queue = program, queue
	}
	if s.backup != nil && program != nil {
		jobs.ResumeData(queue, askCheck, s.checkWork)
	}
}

// checkWork is the check of the originals, asked now or before a restart: what
// has a check that holds is not checked again.
func (s *Service) checkWork(string, struct{}) func(context.Context) error { return s.checkOriginals }

// UseRescan has the check order the scan of a library a change ended in from
// who reads them, cmd/kontor, on the way a change rings for it; order waits for
// nothing.
func (s *Service) UseRescan(order func(library string)) {
	if s.backup != nil {
		s.backup.rescan = order
	}
}

// AskOriginals queues the check of all originals that have none that holds.
// Nothing else starts it.
func (s *Service) AskOriginals() error {
	switch {
	case s.backup == nil:
		return books.ErrNoBackup
	case s.backup.decoder == nil:
		return ErrNoDecoder
	case s.backup.queue.Busy(askCheck, ""):
		return nil // asked twice
	}
	s.backup.checked.Set(books.Progress{})
	s.backup.refused.Store(nil)
	s.backup.failed.Store(nil) // the run reads backup anew
	return jobs.AddData(s.backup.queue, askCheck, "", struct{}{}, s.checkWork)
}

// StopOriginals ends the check; the original it is at stays unchecked.
func (s *Service) StopOriginals() {
	if s.backup != nil && s.backup.queue != nil {
		s.backup.queue.Stop(askCheck, "")
	}
}

// Checking says how far the check is, and why the last one was given up.
func (s *Service) Checking() books.Progress {
	if s.backup == nil || s.backup.queue == nil {
		return books.Progress{}
	}
	running := s.backup.queue.Busy(askCheck, "") // first: a run that ends now has counted all
	err := s.backup.queue.Err(askCheck, "")

	out := s.backup.checked.Get()
	out.Running = running
	if err != nil {
		out.Err = err.Error()
	}
	return out
}

// checkOriginals is the job. A damaged file is no error. An original that the
// disk does not give, or that changed meanwhile, stays unchecked and is told at
// the end; any other error ends the run.
func (s *Service) checkOriginals(ctx context.Context) error {
	if _, err := s.ScanOriginals(ctx); err != nil {
		return err
	}
	found, err := s.awaitRead(ctx)
	if err != nil {
		return err
	}
	var todo []string
	for _, one := range found.matches {
		if toCheck(one) {
			todo = append(todo, one.Name)
		}
	}

	s.backup.checked.Set(books.Progress{Total: len(todo)})
	var first error
	unchecked := 0
	for _, name := range todo {
		err := s.checkOne(ctx, found, name)
		switch {
		case errors.Is(err, errRaw), errors.Is(err, errMoved):
			first, unchecked = cmp.Or(first, err), unchecked+1
		case err != nil:
			return err
		}
		s.backup.checked.Step()
	}
	s.Warm()
	if unchecked > 0 {
		return fmt.Errorf("%d originals not checked, the first: %w", unchecked, first)
	}
	return nil
}

// awaitRead compares once all is read. It waits for what ends by itself, as a
// scan or a change at work, orders the scan of a library that is behind, and is
// errUnsettled for what stays: else nothing is sure and all would be passed
// over. It reads no library itself, so stopping it cuts no scan short.
func (s *Service) awaitRead(ctx context.Context) (compared, error) {
	asked := map[string]ordered{}
	for {
		held, err := s.holdup()
		if err != nil {
			return compared{}, err
		}
		// Not compared while something goes on: that reads all of the database.
		switch {
		case held.passing:
		case held.behind != "":
			if err := s.orderScan(held.behind, asked); err != nil {
				return compared{}, err
			}
		default:
			found, err := s.compare()
			if err != nil || found.all == allRead {
				return found, err
			}
			if held.why != "" {
				return found, fmt.Errorf("%w: %s", errUnsettled, held.why)
			}
		}

		select {
		case <-ctx.Done():
			return compared{}, ctx.Err()
		case <-time.After(books.FixPause):
		}
	}
}

// ordered is the scan the run asked for a library that is behind.
type ordered struct {
	ended, scans int64 // the ended changes and begun scans then
	over         bool  // it was seen to be over
}

// orderScan asks for a scan of a library a change ended in since its last one:
// the one that is due may be hours away, or none is. Once for each count of ended changes, which asked remembers. It is
// errUnsettled once that scan is over and the library still behind.
func (s *Service) orderScan(name string, asked map[string]ordered) error {
	lib := s.books.Library(name)
	ended, err := lib.ChangesEnded()
	if err != nil {
		return err
	}
	last, done := asked[name]
	switch {
	case s.backup.rescan == nil:
		return fmt.Errorf("%w: a change of %s is not read yet", errUnsettled, name)
	case !done || last.ended != ended:
		// Counted first: the scan may begin at once. One that goes on has
		// perhaps looked already; the order then has another follow it.
		begun, _ := s.books.LastScan(name)
		asked[name] = ordered{ended: ended, scans: begun}
		s.backup.rescan(name)
		return nil
	}

	begun, _ := s.books.LastScan(name)
	now, err := s.books.Progress(name)
	if err != nil || now.Running || begun == last.scans {
		return err
	}
	// Seen over twice: a scan counts before it says that it runs.
	if !last.over {
		last.over = true
		asked[name] = last
		return nil
	}
	if now.Err != "" {
		return fmt.Errorf("%w: reading %s: %s", errUnsettled, name, now.Err)
	}
	return fmt.Errorf("%w: %s is read and still not up to date", errUnsettled, name)
}

// holdup is why not all is read.
type holdup struct {
	passing bool   // something goes on that ends by itself
	behind  string // a library to have read, as a change ended since its last scan
	why     string // what stays otherwise
}

func (s *Service) holdup() (out holdup, err error) {
	for _, name := range s.books.Names() {
		one, err := s.holdupIn(name)
		if err != nil || one.passing {
			return one, err
		}
		out.behind = cmp.Or(out.behind, one.behind)
		out.why = cmp.Or(out.why, one.why)
	}

	if !s.backup.turn.TryLock() {
		return holdup{passing: true}, nil // a scan of backup
	}
	s.backup.turn.Unlock()
	if _, scanned := s.backup.whole(); !scanned {
		out.why = cmp.Or(out.why, "the last scan of backup failed")
		return out, nil
	}
	originals, err := s.backup.store.All()
	if i := slices.IndexFunc(originals, unseenPart); i >= 0 {
		out.why = cmp.Or(out.why, "not all of "+originals[i].Name+" in backup can be looked at")
	}
	return out, err
}

// holdupIn is holdup of one library, see settled.
func (s *Service) holdupIn(name string) (out holdup, err error) {
	lib := s.books.Library(name)
	now, err := s.books.Progress(name)
	if err != nil || now.Running {
		return holdup{passing: now.Running}, err
	}
	// A change that is not over ends by itself only while one is at work.
	changing, err := unfinished(lib)
	if err != nil {
		return out, err
	}
	if changing {
		running, err := lib.Changes.Running()
		if err != nil || running {
			return holdup{passing: running}, err
		}
		// It may have ended between the two questions.
		changing, err = unfinished(lib)
		out.passing = !changing
		out.why = "a change of " + name + " is not over"
		return out, err
	}

	ended, err := lib.ChangesEnded()
	_, seen := s.books.LastScan(name)
	if err != nil || ended != seen {
		return holdup{behind: name}, err
	}
	shut, err := lib.Books.Shut()
	if len(shut.Told()) > 0 {
		out.why = "not all folders of " + name + " can be looked at"
	}
	if s.books.Partial(name) {
		out.why = name + " was not read in full"
	}
	return out, err
}

func toCheck(m Match) bool {
	open := m.Check == CheckNone || m.Check == CheckStale || m.Failed == model.CheckUnreadable
	return open && (m.Kind == MatchSure || m.Why == WhyEstimated)
}

// checkOne decodes an original and the m4b it is meant to be, and stores what
// came of it. errMoved if the original or its book changed since begun.
func (s *Service) checkOne(ctx context.Context, begun compared, name string) error {
	// Anew for each: the libraries may have changed while the last was decoded.
	found, err := s.awaitRead(ctx)
	if err != nil {
		return err
	}
	moved := fmt.Errorf("%w: %s", errMoved, name)
	i := found.index(name)
	if i < 0 {
		return moved
	}
	one := found.originals[i]
	if same, err := s.asCatalogued(ctx, one); err != nil || !same {
		return s.lost(ctx, cmp.Or(err, moved))
	}
	if !toCheck(found.matches[i]) {
		if found.matches[i].hasResult() || found.byMeasuring(begun, i) {
			return nil
		}
		return fmt.Errorf("%w: %s (%s)", errMoved, name, found.matches[i].Why)
	}

	check := model.OriginalCheck{Name: name, Verdict: model.CheckOpen}
	if err := s.measure(ctx, one, &check); err != nil {
		return err
	}
	if book, ok := found.meant(i, check); ok {
		err := s.verify(ctx, book, &check)
		if errors.Is(err, errMoved) {
			return moved
		}
		if err != nil {
			return err
		}
	}

	if same, err := s.asCatalogued(ctx, one); err != nil || !same {
		return s.lost(ctx, cmp.Or(err, moved))
	}
	check.At = time.Now()
	return s.backup.store.PutCheck(check)
}

func (c compared) index(name string) int {
	return slices.IndexFunc(c.originals, func(one model.Original) bool { return one.Name == name })
}

// hasResult says whether a check of the original holds, so there is nothing
// to do: as when a change of its book was taken back during the run.
func (m Match) hasResult() bool { return m.Check == CheckGood || m.Check == CheckFailed }

// byMeasuring says whether nothing but what the run measured since it began
// makes the i-th original one not to check: with the checks of then it is one.
func (c compared) byMeasuring(begun compared, i int) bool {
	again := c
	again.checks = begun.checks
	again.match()
	return toCheck(again.matches[i])
}

// lost follows a file that is not as it was: the scan tells a disk that is gone
// from a file that changed, which is err then.
func (s *Service) lost(ctx context.Context, err error) error {
	if !errors.Is(err, errMoved) {
		return err
	}
	if _, gone := s.ScanOriginals(ctx); gone != nil {
		return gone
	}
	return err
}

// asCatalogued says whether an original is on the disk as the catalogue has it.
func (s *Service) asCatalogued(ctx context.Context, one model.Original) (bool, error) {
	now, err := scan.Original(ctx, s.backup.folders, model.RootBackup, one.Name)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	same := now.Loose == one.Loose && now.Problem == one.Problem
	return same && slices.EqualFunc(byFileName(one), byFileName(now), sameFile), nil
}

// measure decodes every audio file of an original, up to the first that cannot
// be read.
func (s *Service) measure(ctx context.Context, one model.Original, check *model.OriginalCheck) error {
	for _, file := range one.Files {
		measured := model.Measured{File: file.File}
		if isSound(file.File) && check.Verdict != model.CheckUnreadable {
			place := model.Place{Root: model.RootBackup, Rel: path.Join(one.Name, file.Name)}
			if one.Loose {
				place.Rel = one.Name
			}
			var err error
			if measured.Length, err = s.decode(ctx, s.backup.folders, place); err != nil {
				return err
			}
			if measured.Length == 0 {
				check.Verdict, check.File = model.CheckUnreadable, path.Join(string(place.Root), place.Rel)
			}
		}
		check.Sources = append(check.Sources, measured)
	}
	return nil
}

// decode is the length of the sound of a file, 0 if it cannot be read. An error
// is not of the file: stopped, no program, or a disk that does not give it.
func (s *Service) decode(ctx context.Context, folders files.Folders, place model.Place) (time.Duration, error) {
	abs, err := folders.Abs(place)
	if err != nil {
		return 0, err
	}
	length, err := s.backup.decoder.Decode(ctx, abs)
	if err != nil || length > 0 {
		return length, err
	}

	// ffmpeg says the same of a damaged file and of a disk that fails.
	err = s.backup.raw(ctx, folders, place)
	switch {
	case ctx.Err() != nil:
		return 0, ctx.Err()
	case err == nil, errors.Is(err, fs.ErrNotExist):
		return 0, nil // of this file; one that is gone is noticed afterwards
	}

	// One file, or all of the disk?
	if gone := mounted(folders, place.Root); gone != nil {
		return 0, gone
	}
	return 0, fmt.Errorf("%w: %s: %w", errRaw, abs, err)
}

// mounted says whether the folder of a library or of backup still has anything
// in it.
func mounted(folders files.Folders, root model.Root) error {
	dirs, loose, _, err := scan.Level(folders, model.Place{Root: root, Rel: "."})
	if err != nil || len(dirs)+len(loose) > 0 {
		return err
	}
	if root == model.RootBackup {
		return errNoneLeft
	}
	return errNoBooks
}

// meant is the one book to compare a measured original with: the one that fits
// its measured lengths, else the one it was matched with before.
func (c compared) meant(i int, check model.OriginalCheck) (shelved, bool) {
	meant := c.matches[i].Books
	if check.Verdict != model.CheckUnreadable {
		again := c
		again.checks = maps.Clone(c.checks)
		again.checks[check.Name] = check
		again.match()
		if len(again.matches[i].Books) == 1 {
			meant = again.matches[i].Books
		}
	}
	if len(meant) != 1 {
		return shelved{}, false
	}
	book, ok := c.book(meant[0])
	return book, ok && book.oneM4B()
}

func (c compared) book(at BookAt) (shelved, bool) {
	i := slices.IndexFunc(c.books, func(b shelved) bool { return b.library == at.Library && b.card.Folder == at.Folder })
	if i < 0 {
		return shelved{}, false
	}
	return c.books[i], true
}

// verify decodes the m4b of a book and compares its length with that of the
// original. errMoved: the book is not on the disk as catalogued, or changed
// while it was decoded.
func (s *Service) verify(ctx context.Context, book shelved, check *model.OriginalCheck) error {
	lib := s.books.Library(book.library)
	before, err := soundNow(lib, book.card.Folder, book.sound)
	if err != nil {
		return err
	}
	if !slices.EqualFunc(book.sound, before, sameStamp) {
		return errMoved
	}
	check.Library, check.Folder = book.library, book.card.Folder

	var length time.Duration
	for _, file := range before {
		measured := model.Measured{File: file}
		if check.Verdict != model.CheckUnreadable {
			place := model.Place{Root: model.RootLibrary, Rel: path.Join(book.card.Folder, file.Name)}
			if measured.Length, err = s.decode(ctx, lib.Folders, place); err != nil {
				return err
			}
			if measured.Length == 0 {
				check.Verdict, check.File = model.CheckUnreadable, path.Join(book.library, place.Rel)
			}
		}
		length += measured.Length
		check.M4B = append(check.M4B, measured)
	}

	after, err := soundNow(lib, book.card.Folder, book.sound)
	if err != nil {
		return err
	}
	if !slices.EqualFunc(before, after, sameFile) {
		return errMoved
	}
	if check.Verdict != model.CheckUnreadable {
		check.Verdict = lengths(check.Sources, length)
	}
	return nil
}

// lengths compares the sum of the sources with the length of the m4b.
func lengths(sources []model.Measured, m4b time.Duration) model.CheckVerdict {
	var sum time.Duration
	parts := 0
	for _, one := range sources {
		if one.Length > 0 {
			sum, parts = sum+one.Length, parts+1
		}
	}
	if (sum - m4b).Abs() > slack(parts) {
		return model.CheckLength
	}
	return model.CheckPassed
}

// soundNow are the files the catalogue names as the audio files of a book, as
// they are on the disk; none if one is gone. What else lies in its folder is of
// no matter: the next scan tells of new ones. An error if the whole library is
// gone.
func soundNow(l *books.Library, folder string, named []model.File) ([]model.File, error) {
	var out []model.File
	for _, file := range named {
		now, err := scan.Stat(l.Folders, model.Place{Root: model.RootLibrary, Rel: path.Join(folder, file.Name)})
		switch {
		case errors.Is(err, fs.ErrNotExist), errors.Is(err, files.ErrOutside):
			return nil, mounted(l.Folders, model.RootLibrary)
		case errors.Is(err, fs.ErrPermission):
			return nil, fmt.Errorf("%w: %w", errRaw, err)
		case err != nil:
			return nil, err
		}
		now.Name = file.Name
		out = append(out, now)
	}
	return out, nil
}

// soundOf are the audio files among the files of a book, by name.
func soundOf(list []model.File) []model.File {
	out := slices.DeleteFunc(slices.Clone(list), func(file model.File) bool { return !isSound(file) })
	slices.SortFunc(out, func(a, b model.File) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// sameStamp is sameFile for the catalogue of a library, which has no Touched.
func sameStamp(a, b model.File) bool {
	return a.Name == b.Name && a.Size == b.Size && a.Changed.Equal(b.Changed)
}

// match matches the originals, with measured lengths where they still hold, and
// says how far each is checked.
func (c *compared) match() {
	originals := slices.Clone(c.originals)
	for i, one := range originals {
		if check, ok := c.checks[one.Name]; ok && sameSources(check, one) {
			originals[i] = measuredAs(one, check)
		}
	}
	c.matches = match(originals, c.books, c.all)

	for i := range c.matches {
		c.checkOf(&c.matches[i], c.originals[i])
		c.matches[i].Seen = books.Shown(byFileName(c.originals[i]))
	}
}

// sameSources says whether the files of an original are those that were checked.
func sameSources(check model.OriginalCheck, one model.Original) bool {
	then := model.Original{}
	for _, file := range check.Sources {
		then.Files = append(then.Files, model.OriginalFile{File: file.File})
	}
	return slices.EqualFunc(byFileName(one), byFileName(then), sameFile)
}

// measuredAs is an original with the lengths a check measured.
func measuredAs(one model.Original, check model.OriginalCheck) model.Original {
	lengths := map[string]time.Duration{}
	for _, file := range check.Sources {
		lengths[file.Name] = file.Length
	}
	one.Files = slices.Clone(one.Files)
	for i, file := range one.Files {
		if length := lengths[file.Name]; length > 0 {
			one.Files[i].Length, one.Files[i].Estimated = length, false
		}
	}
	return one
}

// checkOf says what the check of an original is worth now. It is stale once a
// file of either side differs, the book is gone, or the match means another.
func (c *compared) checkOf(m *Match, one model.Original) {
	check, ok := c.checks[one.Name]
	switch {
	case !ok:
		m.Check = CheckNone
	case !sameSources(check, one), check.Folder != "" && !c.stillBook(check, *m):
		m.Check = CheckStale
	case check.Verdict == model.CheckOpen:
		m.Check = CheckNone
	case check.Verdict == model.CheckPassed:
		m.Check = CheckGood
	default:
		m.Check, m.Failed, m.File = CheckFailed, check.Verdict, check.File
	}
}

func (c *compared) stillBook(check model.OriginalCheck, m Match) bool {
	at := BookAt{Library: check.Library, Folder: check.Folder}
	if len(m.Books) == 1 && m.Books[0] != at {
		return false
	}
	book, ok := c.book(at)
	then := func(a model.File, b model.Measured) bool { return sameStamp(a, b.File) }
	return ok && slices.EqualFunc(book.sound, check.M4B, then)
}
