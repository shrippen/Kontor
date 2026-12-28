// Package originals keeps the originals of the audiobooks: it matches them with
// the books of services/books, checks them and moves them to the trash.
package originals

import (
	"cmp"
	"context"
	"errors"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"kontor/internal/files"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/books"
	"kontor/internal/services/jobs"
)

// errNoneLeft means that backup lost at once all the originals that are known,
// and not by Kontor: another disk, or one not mounted, in its place.
var errNoneLeft = errors.New("none of the known originals is in backup; is it mounted?")

// backup is the folder of the originals and its catalogue.
type backup struct {
	store   *repos.Originals
	folders files.Folders
	// apart says that backup lies in no folder of music or books, nor they in it.
	apart func() error
	turn  sync.Mutex // one scan at a time
	// begun counts the scans, done is the last that ended with all read.
	begun, done atomic.Int64

	decoder Decoder // nil: the program is missing
	queue   *jobs.Queue
	checked books.Tracker // of the run that checks, see check.go
	// raw reads a file as it is, without decoding; a test may have it fail.
	raw func(context.Context, files.Folders, model.Place) error
	// rescan orders the scan of a library; nil: nobody reads them
	rescan func(library string)

	last    atomic.Pointer[moves]       // by the last scan that ended with all read
	failed  atomic.Pointer[scanFailure] // nil: the last scan did not fail
	refused atomic.Pointer[Refusal]
	asking  sync.Mutex // one button at a time, see AskRetire
	kept    matchCache
}

// scanFailure is why a scan of backup failed, and how many originals had come
// back when it began: the page asks again only for another one.
type scanFailure struct {
	returns int
	why     string
}

// moves is what the changes had done to backup when a scan began.
type moves struct {
	retired  map[string]int // how often each name was retired
	returned map[string]int // how often an undo brought each name back
	returns  int            // all of those
}

// Service reads the originals, matches them with the books, checks them and
// moves them to the trash.
type Service struct {
	books  *books.Service
	backup *backup // nil: kontor.yaml names no folder of originals
}

// New returns the service of the originals of these libraries, and guards their
// move to the trash.
func New(shelves *books.Service) *Service {
	s := &Service{books: shelves}
	shelves.GuardRetire(s.mayRetire)
	return s
}

// Resume has the moves that were asked for come back after a restart. Call it
// once books.UseInbox has handed in the queue they wait in.
func (s *Service) Resume() {
	if fixes, _ := s.books.Queues(); fixes != nil {
		jobs.ResumeData(fixes, askRetire, s.retireAgain)
	}
}

// UseOriginals has the originals in backup read and matched with the books.
func (s *Service) UseOriginals(store *repos.Originals, folders files.Folders) {
	s.backup = &backup{store: store, folders: folders, raw: scan.ReadThrough, apart: func() error { return nil }}
}

// AskApart has apart asked before an original goes to the trash, each time: a
// disk may not have answered at the start, or not have been there.
func (s *Service) AskApart(apart func() error) {
	if s.backup != nil {
		s.backup.apart = apart
	}
}

// ScanOriginals reads every original that is new, has changed or could not be
// read, drops those that are gone and returns how many it read. It writes to no
// file. Stopped halfway, the next goes on from there. An error and no change if
// all that was known is gone at once, see stillThere.
func (s *Service) ScanOriginals(ctx context.Context) (read int, err error) {
	if s.backup == nil {
		return 0, books.ErrNoBackup
	}
	s.backup.turn.Lock()
	defer s.backup.turn.Unlock()

	run := s.backup.begun.Add(1)
	// Asked first: what a change does during the scan is not in it.
	before, err := s.backup.changed()
	if err != nil {
		return 0, err
	}
	defer func() { s.backup.note(ctx, before, err) }()

	now, err := scan.Originals(ctx, s.backup.folders, model.RootBackup)
	if err != nil {
		return 0, err
	}
	stored, err := s.backup.store.All()
	if err != nil {
		return 0, err
	}
	if err := s.backup.stillThere(stored, now); err != nil {
		return 0, err
	}
	known := map[string]model.Original{}
	for _, one := range stored {
		known[one.Name] = one
	}

	for _, one := range now {
		was, ok := known[one.Name]
		delete(known, one.Name)
		if ok && unchanged(was, one) {
			continue
		}
		if err := ctx.Err(); err != nil {
			return read, err
		}
		if one, err = s.backup.take(was, one); err != nil {
			return read, err
		}
		if err := s.backup.store.Put(one); err != nil {
			return read, err
		}
		read++
	}

	var gone []string
	for name := range known {
		gone = append(gone, name)
	}
	if err := s.backup.store.Drop(gone); err != nil {
		return read, err
	}
	s.backup.last.Store(&before)
	s.backup.done.Store(run)
	return read, nil
}

func (b *backup) changed() (out moves, err error) {
	retired, err := b.store.Retired()
	if err != nil {
		return out, err
	}
	returned, err := b.store.Returned()
	return moves{retired: counted(retired), returned: counted(returned), returns: len(returned)}, err
}

func counted(names []string) map[string]int {
	out := map[string]int{}
	for _, name := range names {
		out[name]++
	}
	return out
}

// note keeps why a scan failed, for the page; one that was stopped did not.
func (b *backup) note(ctx context.Context, before moves, err error) {
	switch {
	case err == nil:
		b.failed.Store(nil)
	case ctx.Err() == nil:
		b.failed.Store(&scanFailure{before.returns, err.Error()})
	}
}

// present is the list as far as the changes since the last scan allow: what was
// retired is left out, what came back wants a new check.
func (b *backup) present(list []Match) ([]Match, error) {
	now, err := b.changed()
	if err != nil {
		return nil, err
	}
	var then moves
	if last := b.last.Load(); last != nil {
		then = *last
	}

	out := slices.DeleteFunc(slices.Clone(list), func(one Match) bool { return now.retired[one.Name] > then.retired[one.Name] })
	for i, one := range out {
		if now.returned[one.Name] > then.returned[one.Name] {
			out[i].Check, out[i].Failed = CheckNone, ""
		}
	}
	return out, nil
}

// whole gives the number of the scans so far and whether the last of them ended
// with all read.
func (b *backup) whole() (int64, bool) {
	run := b.begun.Load()
	return run, run > 0 && b.done.Load() == run
}

// take reads an original that is new or has changed. Of one in which a file went
// meanwhile, what was known stays, as not read.
func (b *backup) take(known, now model.Original) (model.Original, error) {
	if now.Problem == model.OriginalUnread {
		known.Name, known.Loose, known.Problem = now.Name, now.Loose, now.Problem
		return known, nil
	}
	return b.read(now)
}

// stillThere is errNoneLeft if none of the known originals is found, unless
// Kontor retired each of them.
func (b *backup) stillThere(known, now []model.Original) error {
	found := map[string]bool{}
	for _, one := range now {
		found[one.Name] = true
	}
	if slices.ContainsFunc(known, func(one model.Original) bool { return found[one.Name] }) {
		return nil
	}

	retired, err := b.store.Retired()
	if err != nil {
		return err
	}
	if slices.ContainsFunc(known, func(one model.Original) bool { return !slices.Contains(retired, one.Name) }) {
		return errNoneLeft
	}
	return nil
}

// unchanged says whether an original is as it was read: the same files by size
// and time, and none that could not be read then.
func unchanged(known, now model.Original) bool {
	broken := slices.ContainsFunc(known.Files, func(f model.OriginalFile) bool { return f.Problem != "" })
	same := known.Loose == now.Loose && known.Problem == now.Problem
	return same && !broken && slices.EqualFunc(byFileName(known), byFileName(now), sameFile)
}

// sameFile compares all that changes with a write, also one that kept size and
// time.
func sameFile(a, b model.File) bool {
	return a.Name == b.Name && a.Size == b.Size && a.Changed.Equal(b.Changed) && a.Touched.Equal(b.Touched)
}

func byFileName(one model.Original) []model.File {
	out := filesOfOriginal(one)
	slices.SortFunc(out, func(a, b model.File) int { return cmp.Compare(a.Name, b.Name) })
	return out
}

func filesOfOriginal(one model.Original) (out []model.File) {
	for _, file := range one.Files {
		out = append(out, file.File)
	}
	return out
}

// isSound says whether a file of an original is one of its audio files; macOS
// leaves "._1.mp3" beside "1.mp3".
func isSound(file model.File) bool { return !books.Hidden(file) && scan.Music(file.Name) }

// read opens the audio files of an original and puts them first, in the order
// they are heard. What cannot be read says so in its Problem.
func (b *backup) read(one model.Original) (model.Original, error) {
	place := model.Place{Root: model.RootBackup, Rel: one.Name}
	if one.Loose {
		place.Rel = "."
	}
	var sound, rest []model.File
	for _, file := range filesOfOriginal(one) {
		if isSound(file) {
			sound = append(sound, file)
		} else {
			rest = append(rest, file)
		}
	}
	found, err := scan.Read(b.folders, place, sound)
	if errors.Is(err, files.ErrOutside) {
		one.Problem = model.OriginalOdd // it became a link meanwhile
		return one, nil
	}
	if err != nil {
		return one, err
	}
	books.InOrder(found.Tracks)

	listed := map[string]model.File{}
	for _, file := range sound {
		listed[file.Name] = file
	}
	one.Files = nil
	for _, track := range found.Tracks {
		file := model.OriginalFile{
			File:   listed[found.Below(track)],
			Length: track.Length, Said: books.SaidBy(track), Problem: track.Problem,
		}
		if track.Readable() {
			if file.Estimated, err = scan.Estimated(b.folders, track.Place); err != nil {
				file.Problem = err.Error()
			}
		}
		if file.Problem != "" {
			there, err := scan.Exists(b.folders, track.Place)
			if err != nil {
				return one, err
			}
			if !there {
				one.Problem = model.OriginalUnread
			}
		}
		one.Files = append(one.Files, file)
	}
	for _, file := range rest {
		one.Files = append(one.Files, model.OriginalFile{File: file})
	}
	return one, nil
}

// compared is what the database has of the originals and the books, and what
// follows from it. matches are in the order of originals.
type compared struct {
	originals []model.Original // with the lengths as their heads say
	books     []shelved
	checks    map[string]model.OriginalCheck
	all       coverage
	matches   []Match
}

func (s *Service) compare() (out compared, err error) {
	// Asked before and after: a scan that runs meanwhile changes what is read.
	before, err := s.readNow()
	if err != nil {
		return out, err
	}

	if out.originals, err = s.backup.store.All(); err != nil {
		return out, err
	}
	if out.checks, err = s.backup.store.Checks(); err != nil {
		return out, err
	}
	if out.books, err = s.shelved(); err != nil {
		return out, err
	}

	after, err := s.readNow()
	if err != nil {
		return out, err
	}
	out.all = coverageOf(before, after, out.originals)
	out.match()
	return out, nil
}

// readState is how far all was read at one moment.
type readState struct {
	libraries string // see settled
	run       int64  // of the scans of backup, see whole
	scanned   bool
}

func (s *Service) readNow() (readState, error) {
	run, scanned := s.backup.whole()
	libraries, err := s.settled()
	return readState{libraries: libraries, run: run, scanned: scanned}, err
}

// coverageOf is what was missing while the database was read, between two
// looks at how far all was read.
func coverageOf(before, after readState, stored []model.Original) coverage {
	switch {
	case before.libraries == "" || before.libraries != after.libraries:
		return someRead
	case !before.scanned || !after.scanned || before.run != after.run || slices.ContainsFunc(stored, unseenPart):
		return partRead
	}
	return allRead
}

// unseenPart says whether not all of an original could be looked at.
func unseenPart(one model.Original) bool {
	return one.Problem == model.OriginalShut || one.Problem == model.OriginalUnread
}

// settled is "" if a library is not read in full just now: a book may be missing
// or old. Else it changes with every scan of one.
func (s *Service) settled() (string, error) {
	var out []string
	for _, name := range s.books.Names() {
		lib := s.books.Library(name)
		scans, _ := s.books.LastScan(name)
		unread, err := s.books.Unread(name)
		if err != nil {
			return "", err
		}
		shut, err := lib.Books.Shut()
		if err != nil {
			return "", err
		}
		changing, err := unfinished(lib)
		if err != nil {
			return "", err
		}
		now, err := s.books.Progress(name)
		if err != nil {
			return "", err
		}
		if unread || changing || now.Running || len(shut.Told()) > 0 {
			return "", nil
		}
		out = append(out, strconv.FormatInt(scans, 10))
	}
	return "libraries " + strings.Join(out, " "), nil
}

// unfinished says whether a change of the library is not over.
func unfinished(l *books.Library) (bool, error) {
	if l.Changes == nil {
		return false, nil
	}
	return l.Changes.Unfinished()
}

// shelved are the books of all libraries, in the order of their places.
func (s *Service) shelved() ([]shelved, error) {
	var out []shelved
	for _, name := range s.books.Names() {
		lib := s.books.Library(name)
		cards, err := lib.Books.Cards()
		if err != nil {
			return nil, err
		}
		chapters, err := lib.Books.ChapterStarts()
		if err != nil {
			return nil, err
		}
		files, err := lib.Books.Files()
		if err != nil {
			return nil, err
		}
		for _, card := range cards {
			out = append(out, shelved{library: name, card: card, chapters: chapters[card.Folder], sound: soundOf(files[card.Folder])})
		}
	}
	slices.SortFunc(out, func(a, b shelved) int {
		return books.ByName(path.Join(a.library, a.card.Folder), path.Join(b.library, b.card.Folder))
	})
	return out, nil
}
