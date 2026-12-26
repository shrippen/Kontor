package books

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
	"kontor/internal/services/jobs"
)

// Before an original may go, it and its m4b are decoded to their ends and their
// lengths compared: a head may promise sound that is not there.
//
//	AskOriginals ─► scan backup ─► per original that is sure, or only unsure
//	for its estimated lengths:
//	  disk as catalogued? ─► decode all of it ─► match again ─► decode the m4b
//	  ─► disk still as before? ─► store (else it does not count)
//
// A check is kept until a file of either side changes; whether it still holds
// is told when it is read, see checkOf. So a run that was stopped goes on with
// what has none.

// askCheck is the job that checks the originals.
const askCheck jobs.Kind = "originals"

var (
	// ErrNoDecoder means that nothing can be checked: ffmpeg is missing.
	ErrNoDecoder = errors.New("originals cannot be checked: ffmpeg is missing")
	// errUnsettled means that nothing can be sure as long as not all is read.
	errUnsettled = errors.New("nothing to check while not all is read")
	// errRaw means that the disk does not give the bytes of a file, as with a
	// bad sector.
	errRaw = errors.New("the file cannot be read")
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

// UseDecoder has originals checked, in a queue of their own.
func (s *Service) UseDecoder(program Decoder, queue *jobs.Queue) {
	if s.backup != nil {
		s.backup.decoder, s.backup.queue = program, queue
	}
}

// AskOriginals queues the check of all originals that have none that holds.
// Nothing else starts it.
func (s *Service) AskOriginals() error {
	switch {
	case s.backup == nil:
		return ErrNoBackup
	case s.backup.decoder == nil:
		return ErrNoDecoder
	case s.backup.queue.Busy(askCheck, ""):
		return nil // asked twice
	}
	s.backup.checked.set(Progress{})
	return s.backup.queue.Add(jobs.Job{Kind: askCheck, Run: s.checkOriginals})
}

// StopOriginals ends the check; the original it is at stays unchecked.
func (s *Service) StopOriginals() {
	if s.backup != nil && s.backup.queue != nil {
		s.backup.queue.Stop(askCheck, "")
	}
}

// Checking says how far the check is, and why the last one was given up.
func (s *Service) Checking() Progress {
	if s.backup == nil || s.backup.queue == nil {
		return Progress{}
	}
	running := s.backup.queue.Busy(askCheck, "") // first: a run that ends now has counted all
	err := s.backup.queue.Err(askCheck, "")

	s.backup.checked.mu.Lock()
	defer s.backup.checked.mu.Unlock()
	out := s.backup.checked.now
	out.Running = running
	if err != nil {
		out.Err = err.Error()
	}
	return out
}

// checkOriginals is the job. A damaged file is no error. A file the disk does
// not give leaves its original unchecked and is told at the end; any other
// error ends the run.
func (s *Service) checkOriginals(ctx context.Context) error {
	if _, err := s.ScanOriginals(ctx); err != nil {
		return err
	}
	found, err := s.compare()
	if err != nil {
		return err
	}
	var todo []string
	for _, one := range found.matches {
		if toCheck(one) {
			todo = append(todo, one.Name)
		}
	}
	if len(todo) == 0 && found.all != allRead {
		return fmt.Errorf("%w: %s", errUnsettled, found.all)
	}

	s.backup.checked.set(Progress{Total: len(todo)})
	var first error
	unread := 0
	for _, name := range todo {
		err := s.checkOne(ctx, name)
		switch {
		case errors.Is(err, errRaw):
			first, unread = cmp.Or(first, err), unread+1
		case err != nil:
			return err
		}
		s.backup.checked.step()
	}
	if unread > 0 {
		return fmt.Errorf("%d originals not checked, the first: %w", unread, first)
	}
	return nil
}

func toCheck(m Match) bool {
	open := m.Check == CheckNone || m.Check == CheckStale
	return open && (m.Kind == MatchSure || m.Why == WhyEstimated)
}

// checkOne decodes an original and the m4b it is meant to be, and stores what
// came of it unless a file changed meanwhile.
func (s *Service) checkOne(ctx context.Context, name string) error {
	// Anew for each: the libraries may have changed while the last was decoded.
	found, err := s.compare()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(found.originals, func(one model.Original) bool { return one.Name == name })
	if i < 0 || !toCheck(found.matches[i]) {
		return nil
	}
	one := found.originals[i]
	if same, err := s.asCatalogued(ctx, one); err != nil || !same {
		return s.lost(ctx, err)
	}

	check := model.OriginalCheck{Name: name, Verdict: model.CheckOpen}
	if err := s.measure(ctx, one, &check); err != nil {
		return err
	}
	book, ok := found.meant(i, check)
	if ok {
		if ok, err = s.verify(ctx, book, &check); err != nil || !ok {
			return err
		}
	}

	if same, err := s.asCatalogued(ctx, one); err != nil || !same {
		return s.lost(ctx, err)
	}
	check.At = time.Now()
	return s.backup.store.PutCheck(check)
}

// lost follows a file that is not as it was: the scan tells a disk that is gone
// from a file that changed.
func (s *Service) lost(ctx context.Context, err error) error {
	if err != nil {
		return err
	}
	_, err = s.ScanOriginals(ctx)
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
	err = s.backup.raw(folders, place)
	if errors.Is(err, fs.ErrPermission) || errors.Is(err, fs.ErrNotExist) {
		return 0, nil // of this file; one that is gone is noticed afterwards
	}
	if err == nil {
		return 0, nil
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
	books := c.matches[i].Books
	if check.Verdict != model.CheckUnreadable {
		again := c
		again.checks = maps.Clone(c.checks)
		again.checks[check.Name] = check
		again.match()
		if len(again.matches[i].Books) == 1 {
			books = again.matches[i].Books
		}
	}
	if len(books) != 1 {
		return shelved{}, false
	}
	book, ok := c.book(books[0])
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
// original. false: the book is not on the disk as catalogued, or changed while
// it was decoded, so nothing counts.
func (s *Service) verify(ctx context.Context, book shelved, check *model.OriginalCheck) (bool, error) {
	lib := s.shelves[book.library]
	before, err := lib.soundNow(ctx, book.card.Folder)
	if err != nil || !slices.EqualFunc(book.sound, before, sameStamp) {
		return false, err
	}
	check.Library, check.Folder = book.library, book.card.Folder

	var length time.Duration
	for _, file := range before {
		measured := model.Measured{File: file}
		if check.Verdict != model.CheckUnreadable {
			place := model.Place{Root: model.RootLibrary, Rel: path.Join(book.card.Folder, file.Name)}
			if measured.Length, err = s.decode(ctx, lib.Folders, place); err != nil {
				return false, err
			}
			if measured.Length == 0 {
				check.Verdict, check.File = model.CheckUnreadable, path.Join(book.library, place.Rel)
			}
		}
		length += measured.Length
		check.M4B = append(check.M4B, measured)
	}

	after, err := lib.soundNow(ctx, book.card.Folder)
	if err != nil || !slices.EqualFunc(before, after, sameFile) {
		return false, err
	}
	if check.Verdict != model.CheckUnreadable {
		check.Verdict = lengths(check.Sources, length)
	}
	return true, nil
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

// soundNow are the audio files of a book as they are on the disk, by name; none
// if its folder is gone. An error if the whole library is.
func (l *shelf) soundNow(ctx context.Context, folder string) ([]model.File, error) {
	list, _, err := scan.Tree(ctx, l.Folders, model.Place{Root: model.RootLibrary, Rel: folder})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	out := soundOf(list)
	if len(out) > 0 {
		return out, nil
	}
	return nil, mounted(l.Folders, model.RootLibrary)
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
