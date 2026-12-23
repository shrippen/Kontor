package books

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"kontor/internal/drivers/ffmpeg"
	"kontor/internal/files/scan"
	"kontor/internal/files/watch"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
)

// m4b is the format every book is taken in as.
const m4b = ".m4b"

// Joiner makes one m4b of the files of a book (drivers/ffmpeg).
type Joiner interface {
	Join(ctx context.Context, parts []ffmpeg.Part, chapters []model.Chapter, to string, progress func(time.Duration)) error
}

// Inbox is what the libraries share to take books in:
//
//	auto/Audiobooks/Fog ─Watch─► waiting book ─AskPreview─► joined m4b, plan ─AskStore─► library
//
// The queue is its own: building a book takes long and must not hold up what
// the owner asks for of the music.
type Inbox struct {
	Waiting *repos.WaitingBooks
	Queue   *jobs.Queue
	Joiner  Joiner        // nil: the program is missing
	Quiet   time.Duration // a folder written to is left alone this long
}

// inbox is Inbox with how far the joining is.
type inbox struct {
	Inbox
	mu     sync.Mutex
	joined map[string]Progress // by folder, in percent
}

// UseInbox has the libraries take in what lies in their folders of the inbox.
func (s *Service) UseInbox(in Inbox) { s.in = &inbox{Inbox: in, joined: map[string]Progress{}} }

// Watch keeps the list of waiting books up to date until ctx ends. It takes
// nothing in: that is up to the owner.
func (s *Service) Watch(ctx context.Context) {
	if len(s.names) == 0 {
		return
	}
	var roots []string
	// All libraries have one inbox.
	root, err := s.shelves[s.names[0]].Folders.Abs(model.Place{Root: model.RootInbox, Rel: model.LaneAuto})
	if err != nil {
		slog.Warn("the inbox of the audiobooks is not watched", "err", err)
	} else {
		roots = append(roots, root)
	}
	watch.Follow(ctx, roots, s.in.Quiet, func() {
		if err := s.catchUp(ctx); err != nil && ctx.Err() == nil {
			slog.Error("look for audiobooks in the inbox", "err", err)
		}
	})
}

// catchUp looks again while books are left out that a change is moving: it may
// end without another write to the inbox.
func (s *Service) catchUp(ctx context.Context) error {
	for {
		seen, err := s.pass(ctx, time.Now())
		if err != nil || seen == all {
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(max(s.in.Quiet, time.Second)):
		}
	}
}

// unit is a folder that is one book, with the files in it and below.
type unit struct {
	lib   *shelf
	files []model.File
}

// quiet says whether nobody wrote to the files since.
func (u unit) quiet(since time.Time) bool {
	return !slices.ContainsFunc(u.files, func(f model.File) bool { return f.Touched.After(since) })
}

// aside names the hidden files below the folder: they go to the trash with the
// book though it has nothing of them. A folder of a library is no book.
func (u unit) aside(place model.Place) ([]string, error) {
	if strings.EqualFold(place.Rel, u.lib.Inbox) {
		return nil, nil
	}
	names, err := scan.Names(u.lib.Folders, place)
	if err != nil {
		return nil, err
	}
	known := map[string]bool{}
	for _, file := range u.files {
		known[file.Name] = true
	}
	var out []string
	for _, name := range names {
		if !known[name] {
			out = append(out, strings.ToValidUTF8(name, "\uFFFD")) // as the list keeps it
		}
	}
	return out, nil
}

// units finds the books in the inbox: each folder below that of a library,
// with all its subfolders. Audio files in the folder of the library itself
// are a unit too, which is no book. there is false when the inbox has no auto:
// it is not mounted.
func (s *Service) units(ctx context.Context) (out map[string]unit, there bool, err error) {
	folders := s.shelves[s.names[0]].Folders
	there, err = scan.Exists(folders, model.Place{Root: model.RootInbox, Rel: model.LaneAuto})
	if err != nil || !there {
		return nil, false, err
	}
	audio, bare, err := scan.List(ctx, folders, model.RootInbox)
	if err != nil {
		return nil, false, err
	}

	out = map[string]unit{}
	for _, folder := range slices.Concat(keys(audio), keys(bare)) {
		lib, book := s.bookOf(folder)
		if lib == nil {
			continue
		}
		one := unit{lib: lib, files: out[book].files}
		for _, file := range slices.Concat(audio[folder], bare[folder]) {
			file.Name = strings.TrimPrefix(path.Join(folder, file.Name), book+"/")
			one.files = append(one.files, file)
		}
		out[book] = one
	}
	for folder, one := range out {
		one.files = ofBook(one.files)
		if out[folder] = one; !sounds(one.files) {
			delete(out, folder)
		}
	}
	return out, true, nil
}

func keys(folders map[string][]model.File) []string {
	var out []string
	for folder := range folders {
		out = append(out, folder)
	}
	slices.Sort(out)
	return out
}

// bookOf finds the library a folder of the inbox is for and the folder of the
// book it belongs to; nil for one of the music. Upper and lower case are one:
// a file system may treat both as one folder.
//
//	auto/Audiobooks/Fog/CD1 ─► auto/Audiobooks/Fog
func (s *Service) bookOf(folder string) (lib *shelf, book string) {
	parts := strings.Split(folder, "/")
	if len(parts) < 2 {
		return nil, ""
	}
	for _, name := range s.names {
		if strings.EqualFold(path.Join(parts[:2]...), s.shelves[name].Inbox) {
			return s.shelves[name], path.Join(parts[:min(len(parts), 3)]...)
		}
	}
	return nil, ""
}

// seen says what a pass looked at.
type seen int

const (
	all  seen = iota
	some      // a change was moving a book
)

// Pass compares the inbox with the books that wait: it reads what is new or
// changed and quiet, and forgets what is gone. A book that a change moves
// meanwhile, or may still, stays as it is.
func (s *Service) Pass(ctx context.Context, now time.Time) error {
	_, err := s.pass(ctx, now)
	return err
}

func (s *Service) pass(ctx context.Context, now time.Time) (seen, error) {
	// First of all: what a change moves from here on makes the rest outdated.
	look, err := s.in.Waiting.Look()
	if err != nil {
		return all, err
	}
	units, there, err := s.units(ctx)
	if err != nil || !there {
		return all, err
	}
	waiting, err := s.in.Waiting.All()
	if err != nil {
		return all, err
	}

	var left []string
	before := map[string]model.WaitingBook{}
	for _, book := range waiting {
		before[book.Folder] = book
		if _, here := units[book.Folder]; here {
			continue
		}
		done, err := s.in.Waiting.Gone(look, book.Folder)
		if err != nil {
			return all, err
		}
		if !done {
			left = append(left, book.Folder)
		}
	}
	for folder, one := range units {
		if !one.quiet(now.Add(-s.in.Quiet)) {
			continue
		}
		done, err := s.wait(ctx, look, folder, one, before[folder])
		if err != nil {
			return all, err
		}
		if !done {
			left = append(left, folder)
		}
	}
	if err := s.tidy(); err != nil {
		return all, err
	}
	return s.missed(left)
}

// missed says whether a book left out is worth another look soon. A stuck
// change is not: it waits for the owner, and going on writes to the inbox.
func (s *Service) missed(folders []string) (seen, error) {
	for _, folder := range folders {
		_, state, err := s.shelves[s.names[0]].Changes.Tried(folder)
		if err != nil {
			return all, err
		}
		if state != model.StateStuck {
			return some, nil
		}
	}
	return all, nil
}

// wait reads a book of the inbox and puts it on the list, unless it is there
// as it is. done is false if a change moves it.
func (s *Service) wait(ctx context.Context, look repos.Look, folder string, one unit, before model.WaitingBook) (done bool, err error) {
	place := model.Place{Root: model.RootInbox, Rel: folder}
	aside, err := one.aside(place)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil // something moves it
	}
	if err != nil {
		return false, err
	}

	preview := repos.DropPreview
	if before.Library == one.lib.Name && scan.Same(filesOf(before), one.files) {
		if slices.Equal(before.Hidden, aside) && !before.Again && (!before.Unchaptered || s.chapters == nil) {
			return true, nil
		}
		preview = repos.KeepPreview
	}

	found := model.WaitingBook{Library: one.lib.Name, Problem: model.BookLoose}
	if strings.EqualFold(folder, one.lib.Inbox) {
		found.BookEntry = loose(folder, one.files)
	} else {
		entry, err := s.read(ctx, one.lib, place, one.files)
		if err != nil {
			return false, err
		}
		found.BookEntry, found.Problem = entry, problemOf(entry)
	}
	found.Hidden = aside

	there, err := scan.Exists(one.lib.Folders, place)
	if err != nil || !there {
		return true, err // it moved while it was read
	}
	return s.in.Waiting.Put(look, found, preview)
}

func filesOf(book model.WaitingBook) []model.File {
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
	slices.SortStableFunc(out.Files, func(a, b model.BookFile) int { return rank(a) - rank(b) })
	return out
}

// rank puts audio files first.
func rank(file model.BookFile) int {
	if scan.Music(file.Name) {
		return 0
	}
	return 1
}

// problemOf says why a folder cannot become one book. An m4b is a book of its
// own: beside others one of them would go to the trash unheard.
func problemOf(entry model.BookEntry) model.BookProblem {
	ready := slices.ContainsFunc(entry.Files[:entry.Audio], func(f model.BookFile) bool { return isM4B(f.Name) })
	switch {
	case ready && entry.Audio > 1:
		return model.BookSeveral
	case entry.Broken > 0:
		return model.BookBroken
	}
	return ""
}

func isM4B(name string) bool { return strings.EqualFold(path.Ext(name), m4b) }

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
// its preview needs, and what a change needs that is not over.
func (s *Service) tidyWork() error {
	lib := s.shelves[s.names[0]]
	needed := map[string]bool{}
	waiting, err := s.in.Waiting.All()
	if err != nil {
		return err
	}
	joined, err := lib.Changes.Joined()
	if err != nil {
		return err
	}
	for _, book := range waiting {
		needed[book.Work] = true
	}
	for _, file := range joined {
		needed[path.Dir(file)] = true
	}
	return lib.Folders.TidyWork(func(name string) bool { return needed[name] })
}
