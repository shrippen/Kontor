package books

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"path"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"kontor/internal/drivers/ffmpeg"
	"kontor/internal/files"
	"kontor/internal/files/scan"
	"kontor/internal/files/watch"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
)

// M4B is the format every book is taken in as.
const M4B = ".m4b"

// awayKept is how long all is kept of a book whose folder is gone: a disk may be back
// only after days.
const awayKept = 30 * 24 * time.Hour

// errNowhere is a folder that cannot be read, for its link has no end.
var errNowhere = errors.New("a link to nothing")

// Joiner makes one m4b of the files of a book (drivers/ffmpeg).
type Joiner interface {
	Join(ctx context.Context, parts []ffmpeg.Part, chapters []model.Chapter, to string, progress func(time.Duration)) error
}

// Inbox is what the libraries share to take books in:
//
//	auto/Audiobooks/Fog ─Watch─► waiting book ─AskPreview─► joined m4b, plan ─AskStore─► library
//	                                 └─ sure: auto.go ──────────────────────────────────┘
//
// Books in preview/Audiobooks go the same way, but never the lower one (lane.go).
//
// The queue is its own: building a book takes long and must not hold up what
// the owner asks for of the music.
type Inbox struct {
	Waiting *repos.WaitingBooks
	Queue   *jobs.Queue
	Joiner  Joiner // nil: the program is missing
	// Asks is the queue for what is asked of the services, beside the long joining.
	Asks        *jobs.Queue
	Audible     Audible
	Covers      Covers
	Audnexus    Audnexus
	MusicBrainz MusicBrainz
	// Fixes is the queue for what is put right in the libraries: many books at
	// once take long, and none of those in the inbox waits for them.
	Fixes *jobs.Queue
	// Looks is the queue for the looks at what lies around the books. They only
	// read, and wait for no run.
	Looks *jobs.Queue
	Quiet time.Duration // a folder written to is left alone this long
}

// inbox is Inbox with how far the joining is.
type inbox struct {
	Inbox
	mu     sync.Mutex
	joined map[string]Progress          // by folder, in percent
	asked  map[string]model.BookService // by folder: who was asked last; only its failure counts
	agreed map[int64]string             // the previews that are taken in now, with what the owner said yes to
	auto   auto                         // under Service.turn
	// room is what a root has left, now the time; tests have others.
	room func(files.Folders, model.Root) (files.Room, error)
	now  func() time.Time
}

// UseInbox has the libraries take in what lies in their folders of the inbox.
func (s *Service) UseInbox(in Inbox) {
	if in.Asks == nil {
		in.Asks = jobs.New() // never served: nothing is asked
	}
	if in.Fixes == nil {
		in.Fixes = jobs.New()
	}
	if in.Looks == nil {
		in.Looks = jobs.New()
	}
	s.in = &inbox{Inbox: in, joined: map[string]Progress{}, asked: map[string]model.BookService{}, agreed: map[int64]string{}, auto: auto{rest: map[string]rest{}}, room: files.Folders.Room, now: time.Now}
	s.resumeInbox()
	for _, lib := range s.shelves {
		if lib.Changes != nil {
			lib.Changes.Guard(s.mayStore)
		}
	}
}

// OnPass has begin told of each pass of Watch, and its done once that is
// over. Call it before Watch.
func (s *Service) OnPass(begin func() (done func())) { s.onPass = begin }

// Watch keeps the list of waiting books up to date until ctx ends, and has those
// that are sure taken in; all others are up to the owner.
func (s *Service) Watch(ctx context.Context) {
	if len(s.names) == 0 {
		return
	}
	var roots []string
	// All libraries have one inbox.
	for _, lane := range bookLanes {
		root, err := s.shelves[s.names[0]].Folders.Abs(model.Place{Root: model.RootInbox, Rel: lane})
		if err != nil {
			slog.Warn("the inbox of the audiobooks is not watched", "folder", lane, "err", err)
			continue
		}
		roots = append(roots, root)
	}
	again := later{first: max(s.in.Quiet, time.Second)}
	defer again.stop()
	watch.Follow(ctx, roots, s.in.Quiet, func() {
		again.run(func() left {
			if s.onPass != nil {
				defer s.onPass()()
			}
			return s.glance(ctx)
		})
	})
}

// glance is one pass of Watch.
func (s *Service) glance(ctx context.Context) left {
	out, err := s.pass(ctx, time.Now())
	if err != nil && ctx.Err() == nil {
		slog.Error("look for audiobooks in the inbox", "err", err)
	}
	s.recheck()
	s.autoStart()
	return out
}

// unit is a folder that is one book, with the files in it and below.
type unit struct {
	lib    *shelf
	files  []model.File
	hidden []string // files that go to the trash with the book though it has nothing of them
	err    error    // why not all of it is known
}

// unit lists the files of a folder of the inbox.
func (l *shelf) unit(ctx context.Context, folder string) unit {
	list, aside, err := scan.Tree(ctx, l.Folders, model.Place{Root: model.RootInbox, Rel: folder})
	for _, file := range list {
		if Hidden(file) {
			aside = append(aside, file.Name)
		}
	}
	for i := range aside {
		aside[i] = kept(aside[i])
	}
	return unit{lib: l, files: ofBook(list), hidden: aside, err: err}
}

// kept is a name as the list keeps it: JSON holds no other than UTF-8.
func kept(name string) string { return string([]rune(name)) }

// quiet says whether nobody wrote to the files since.
func (u unit) quiet(since time.Time) bool {
	return !slices.ContainsFunc(u.files, func(f model.File) bool { return f.Touched.After(since) })
}

// flaw says what keeps the owner from taking in a book whatever it is, or "".
func (u unit) flaw(folder string) (model.BookProblem, string) {
	if !utf8.ValidString(folder) {
		return model.BookName, fmt.Sprintf("%q", path.Base(folder))
	}
	bad := func(f model.File) bool { return scan.Music(f.Name) && !utf8.ValidString(f.Name) }
	if i := slices.IndexFunc(u.files, bad); i >= 0 {
		return model.BookName, fmt.Sprintf("%q", u.files[i].Name)
	}
	if u.err != nil {
		return model.BookUnread, u.err.Error()
	}
	return "", ""
}

// units finds the books in the inbox: each folder below that of a library in
// auto or preview, with all its subfolders. Audio files in the folder of the
// library itself are a unit too, which is no book. there has the lanes the
// inbox has: none means it is not mounted. What cannot be read is the err of its
// unit alone.
func (s *Service) units(ctx context.Context) (out map[string]unit, there []string, err error) {
	out = map[string]unit{}
	for _, lane := range bookLanes {
		found, err := s.lane(ctx, lane, out)
		if err != nil {
			return nil, nil, err
		}
		if found {
			there = append(there, lane)
		}
	}
	for folder, one := range out {
		if one.err == nil && !sounds(one.files) {
			delete(out, folder)
		}
	}
	return out, there, ctx.Err()
}

// lane adds the units of one lane; there is false when the inbox has none.
func (s *Service) lane(ctx context.Context, lane string, out map[string]unit) (there bool, err error) {
	folders, top := s.shelves[s.names[0]].Folders, model.Place{Root: model.RootInbox, Rel: lane}
	there, err = scan.Exists(folders, top)
	if err != nil || !there {
		return false, err
	}
	dirs, _, odd, err := scan.Level(folders, top)
	if err != nil {
		return false, err
	}
	for _, name := range slices.Concat(dirs, odd) {
		folder := path.Join(lane, name)
		if lib := s.libraryOf(folder); lib != nil {
			lib.units(ctx, folder, out)
		}
	}
	return true, nil
}

// units adds those of one library, whose folder of the inbox is top.
func (l *shelf) units(ctx context.Context, top string, out map[string]unit) {
	dirs, list, odd, err := scan.Level(l.Folders, model.Place{Root: model.RootInbox, Rel: top})
	if errors.Is(err, fs.ErrNotExist) {
		// Still there, so nothing moves it: it leads to a disk that is not mounted.
		if there, _ := scan.Exists(l.Folders, model.Place{Root: model.RootInbox, Rel: top}); there {
			err = errNowhere
		}
	}
	out[top] = unit{lib: l, files: ofBook(list), err: err}
	for _, name := range slices.Concat(dirs, odd) {
		folder := path.Join(top, name)
		out[folder] = l.unit(ctx, folder)
	}
}

// libraryOf finds the library a folder of auto or preview is for; nil for one of the
// music. Upper and lower case are one, and so are the Unicode forms: a file
// system may treat both as one folder. Two such folders side by side are both
// of the library, each with its books under its own name.
func (s *Service) libraryOf(folder string) *shelf {
	for _, name := range s.names {
		if s.shelves[name].isInbox(folder) {
			return s.shelves[name]
		}
	}
	return nil
}

// left says whether a pass left a book out.
type left int

const (
	none left = iota
	some      // something moves it: another pass has to look again
)

// Pass compares the inbox with the books that wait: it reads what is new or
// changed and quiet, and forgets what is gone. A book that a change moves
// meanwhile, or may still, stays as it is. What fails for one book holds up
// neither the others nor the clearing of the work folder.
func (s *Service) Pass(ctx context.Context, now time.Time) error {
	_, err := s.pass(ctx, now)
	return err
}

func (s *Service) pass(ctx context.Context, now time.Time) (left, error) {
	// First of all: what a change moves from here on makes the rest outdated.
	look, err := s.in.Waiting.Look()
	if err != nil {
		return none, err
	}
	units, there, err := s.units(ctx)
	s.keepUnseen(ctx, units, err)
	if err != nil || len(there) == 0 {
		return none, err
	}
	waiting, err := s.in.Waiting.All()
	if err != nil {
		return none, err
	}
	away, err := s.in.Waiting.Away()
	if err != nil {
		return none, err
	}

	out := none
	var errs []error
	note := func(folder string, done bool, err error) {
		if err != nil {
			errs = append(errs, fmt.Errorf("%q: %w", folder, err))
		} else if !done {
			out = some
		}
	}
	before := map[string]model.WaitingBook{}
	for _, book := range slices.Concat(waiting, away) {
		before[book.Folder] = book
		one, here := units[book.Folder]
		// Other files lie there, as after a swap: those it had may be elsewhere by now.
		if here && !scan.Same(FilesOf(book), keptAll(one.files)) {
			if err := s.barBegun(book); err != nil {
				note(book.Folder, false, err)
				units[book.Folder] = unit{err: fs.ErrNotExist} // not read, so the next pass bars it
			}
		}
		if here || unknowable(units, there, book.Folder) {
			continue
		}
		done, err := s.gone(look, book, now)
		note(book.Folder, done, err)
	}
	for folder, one := range units {
		if ctx.Err() != nil {
			return none, ctx.Err()
		}
		if one.quiet(now.Add(-s.in.Quiet)) {
			done, err := s.wait(ctx, look, folder, one, before[folder])
			note(folder, done, err)
		}
	}
	return out, errors.Join(append(errs, s.tidy())...)
}

// unknowable says whether nobody knows what lies where a book was: in the folder
// of a library that cannot be read, or in a lane that is not there.
func unknowable(units map[string]unit, there []string, folder string) bool {
	return units[path.Dir(folder)].err != nil || !slices.Contains(there, laneOf(folder))
}

// gone takes a book off the list whose folder is not there. It may be back, here or in
// another folder, also with others of its files, so it is noted whose it is:
//
//	the disk of the inbox is not mounted, a folder is moved for a while or for good
func (s *Service) gone(look repos.Look, book model.WaitingBook, now time.Time) (done bool, err error) {
	if !book.Gone.IsZero() {
		if now.Sub(book.Gone) > awayKept {
			err = s.in.Waiting.Drop(book.Folder)
		}
		return true, err
	}
	owned, err := round{s: s}.owned(book)
	if err == nil && owned && noted(book).Of == "" { // else that is kept, or it is another
		err = s.begun(book)
	}
	if err == nil {
		err = s.barBegun(book)
	}
	if err != nil {
		return false, err
	}
	imported, err := s.imported(book)
	if err == nil && imported {
		err = s.keepTaken(book)
	}
	if err != nil {
		return false, err
	}
	return s.in.Waiting.Gone(look, book.Folder, now)
}

// imported says whether the preview of a book was taken in, by the command line or before
// a crash.
func (s *Service) imported(book model.WaitingBook) (bool, error) {
	lib := s.shelves[book.Library]
	if book.Plan == 0 || lib == nil {
		return false, nil
	}
	planned, err := lib.Changes.Get(book.Plan)
	if errors.Is(err, repos.ErrNoChange) {
		return false, nil
	}
	return planned.State == model.StateApplied, err
}

// wait reads a book of the inbox and puts it on the list, unless it is there
// as it is. done is false if something moves it.
func (s *Service) wait(ctx context.Context, look repos.Look, folder string, one unit, before model.WaitingBook) (done bool, err error) {
	if errors.Is(one.err, fs.ErrNotExist) {
		return false, nil
	}
	if problem, flaw := one.flaw(folder); problem != "" {
		return s.flawed(look, folder, one, before, problem, flaw)
	}

	preview := repos.DropPreview
	if before.Library == one.lib.Name && scan.Same(FilesOf(before), keptAll(one.files)) {
		if slices.Equal(before.Hidden, one.hidden) && s.wasRead(before) {
			return s.back(look, before)
		}
		preview = repos.KeepPreview
	}

	place := model.Place{Root: model.RootInbox, Rel: folder}
	found := model.WaitingBook{Library: one.lib.Name, Problem: model.BookLoose}
	if one.lib.isInbox(folder) {
		found.BookEntry = loose(folder, one.files)
	} else {
		entry, err := s.read(ctx, one.lib, place, one.files)
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		if err != nil {
			return s.flawed(look, folder, one, before, model.BookUnread, err.Error())
		}
		stamp(entry.Files, one.files)
		found.BookEntry, found.Problem = entry, ProblemOf(entry.Files[:entry.Audio], entry.Broken)
	}
	found.Hidden = one.hidden

	there, err := scan.Exists(one.lib.Folders, place)
	if err != nil || !there {
		return true, err // it moved while it was read
	}
	return s.in.Waiting.Put(look, found, preview)
}

// stamp says of each file of a book when it arrived; reading its tags loses
// that.
func stamp(files []model.BookFile, listed []model.File) {
	touched := map[string]time.Time{}
	for _, f := range listed {
		touched[f.Name] = f.Touched
	}
	for i := range files {
		files[i].Touched = touched[files[i].Name]
	}
}

// back puts a book that is as it was on the list again, if it was gone.
func (s *Service) back(look repos.Look, book model.WaitingBook) (done bool, err error) {
	if book.Gone.IsZero() {
		return true, nil
	}
	return s.in.Waiting.Put(look, book, repos.KeepPreview)
}

// wasRead says whether all of a book is known, as far as it can be.
func (s *Service) wasRead(book model.WaitingBook) bool {
	return book.Flaw == "" && !book.Again && (!book.Unchaptered || s.chapters == nil) && (book.Problem == model.BookLoose || heard(book))
}

// flawed puts a book on the list with why it cannot be read. What is known of
// it stays while its files do, also its preview: the owner may only have to
// unlock a folder.
func (s *Service) flawed(look repos.Look, folder string, one unit, before model.WaitingBook, problem model.BookProblem, flaw string) (done bool, err error) {
	files, aside := one.withUnseen(folder, before)
	found, preview := before, repos.KeepPreview
	if before.Library != one.lib.Name || !scan.Same(FilesOf(before), files) {
		found = model.WaitingBook{Library: one.lib.Name, BookEntry: loose(folder, files)}
		preview = repos.DropPreview
	} else if before.Problem == problem && before.Flaw == flaw && slices.Equal(before.Hidden, aside) {
		return s.back(look, before)
	}
	found.Hidden, found.Problem, found.Flaw = aside, problem, flaw
	return s.in.Waiting.Put(look, found, preview)
}

// withUnseen are the files and the hidden ones of a unit not all of which can
// be read, with those known before that may lie there still, in a shut folder.
func (u unit) withUnseen(folder string, before model.WaitingBook) (files []model.File, aside []string) {
	files, aside = keptAll(u.files), slices.Clone(u.hidden)
	gone := func(name string) bool {
		there, err := scan.Exists(u.lib.Folders, model.Place{Root: model.RootInbox, Rel: path.Join(folder, name)})
		return err == nil && !there || errors.Is(err, syscall.ENOTDIR) // a file took the place of its folder
	}
	for _, file := range FilesOf(before) {
		known := slices.ContainsFunc(files, func(f model.File) bool { return f.Name == file.Name })
		if !known && !gone(file.Name) {
			files = append(files, file)
		}
	}
	for _, name := range before.Hidden {
		if !slices.Contains(aside, name) && !gone(name) {
			aside = append(aside, name)
		}
	}
	return files, aside
}

func keptAll(files []model.File) []model.File {
	out := slices.Clone(files)
	for i := range out {
		out[i].Name = kept(out[i].Name)
	}
	return out
}

// FilesOf are the files of a waiting book, as they are on disk.
func FilesOf(book model.WaitingBook) []model.File {
	out := make([]model.File, len(book.Files))
	for i, file := range book.Files {
		out[i] = file.File
	}
	return out
}

// loose lists the audio files that lie in no folder of their own: nobody can
// tell which of them are one book.
func loose(folder string, files []model.File) model.BookEntry {
	out := model.BookEntry{Folder: folder}
	for _, file := range files {
		if scan.Music(file.Name) {
			out.Audio++
		}
		out.Files = append(out.Files, model.BookFile{File: file})
	}
	slices.SortStableFunc(out.Files, func(a, b model.BookFile) int { return Rank(a) - Rank(b) })
	return out
}

// Rank puts audio files first.
func Rank(file model.BookFile) int {
	if scan.Music(file.Name) {
		return 0
	}
	return 1
}

// ProblemOf says why a folder cannot become one book. An m4b is a book of its
// own: beside others one of them would go to the trash unheard.
func ProblemOf(audio []model.BookFile, broken int) model.BookProblem {
	ready := slices.ContainsFunc(audio, func(f model.BookFile) bool { return IsM4B(f.Name) })
	switch {
	case ready && len(audio) > 1:
		return model.BookSeveral
	case broken > 0:
		return model.BookBroken
	}
	return ""
}

// IsM4B says whether a file is one by its name.
func IsM4B(name string) bool { return strings.EqualFold(path.Ext(name), M4B) }

// tidy queues the removal of joined files nobody needs any more. In the queue
// it never meets a build.
func (s *Service) tidy() error {
	if !s.in.Queue.Serving() || s.in.Queue.Busy(askTidy, "") {
		return nil
	}
	err := s.in.Queue.Add(jobs.Job{Kind: askTidy, Run: func(context.Context) error { return s.tidyWork() }})
	if errors.Is(err, jobs.ErrFull) {
		return nil // the next pass comes
	}
	return err
}

// tidyWork leaves in the work folder what a waiting book was joined to, which
// its preview needs, also while the book is gone, and what a change needs that
// is not over.
func (s *Service) tidyWork() error {
	lib := s.shelves[s.names[0]]
	needed := map[string]bool{}
	waiting, err := s.in.Waiting.All()
	if err != nil {
		return err
	}
	away, err := s.in.Waiting.Away()
	if err != nil {
		return err
	}
	joined, err := lib.Changes.Joined()
	if err != nil {
		return err
	}
	for _, book := range slices.Concat(waiting, away) {
		needed[book.Work] = true
	}
	for _, file := range joined {
		needed[path.Dir(file)] = true
	}
	return lib.Folders.TidyWork(func(name string) bool { return needed[name] })
}
