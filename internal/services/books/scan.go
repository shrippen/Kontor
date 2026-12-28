package books

import (
	"cmp"
	"context"
	"iter"
	"log/slog"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/repos"
)

// readers is how many books of a library are read at once. They wait for the
// disk; few leave it and the CPU to a scan of the music.
const readers = 2

// disc is a folder that holds a part of the book in the folder above, as
// audiobookshelf has it: "CD1", "Disc 02".
var disc = regexp.MustCompile(`(?i)^(cd|dis[ck])[ _-]*\d{1,3}$`)

// IsDisc says whether a folder has the name of a disc of a book.
func IsDisc(folder string) bool { return disc.MatchString(folder) }

// ScanHook is told of each scan of a library as it begins, and by what it returns
// of how it ended. So services/bookcare learns of scans, which know nothing of it.
type ScanHook func(library string) (over func(error))

// unheeded is the hook while nobody asks to be told.
func unheeded(string) func(error) { return func(error) {} }

// systemFiles are of no book, nor is what macOS leaves beside each file, "._x".
var systemFiles = []string{".ds_store", "thumbs.db", "desktop.ini", ".directory", ".nomedia"}

// SystemFile says whether a file name, in lower case, is one of them.
func SystemFile(name string) bool { return slices.Contains(systemFiles, name) }

// Result counts what a scan did.
type Result struct {
	Books int // in the library now
	Read  int // new or changed
	Gone  int
}

// Scan reads every book of a library that is new, has changed since the last
// time or could not be read then. Stopped halfway, the next goes on from there.
//
// still runs the look at the folders while no change moves any; it may refuse.
// Reading the books takes long and runs after it, so changes need not wait: a
// book that moves meanwhile is left to the next scan.
func (s *Service) Scan(ctx context.Context, library string, still func(look func() error) error) (Result, error) {
	return s.scanAs(ctx, library, still, model.ReadChanged)
}

// Rebuild is Scan that reads every book anew (A-04). Each is replaced in one
// step: broken off, a further call ends the work.
func (s *Service) Rebuild(ctx context.Context, library string, still func(look func() error) error) (Result, error) {
	return s.scanAs(ctx, library, still, model.ReadAll)
}

func (s *Service) scanAs(ctx context.Context, library string, still func(look func() error) error, mode model.Reading) (Result, error) {
	found, err := s.shelf(library)
	if err != nil {
		return Result{}, err
	}

	found.scans.Add(1)
	found.progress.Set(Progress{Running: true})
	over := s.scanned(library)
	var result Result
	var todo map[string][]model.File
	var ended int64
	// First without the lock: a folder that does not answer must not hold up
	// the changes of the others. look asks again, as the wait can be long.
	if err = identify(found); err == nil {
		err = still(func() error {
			var err error
			if ended, err = found.ChangesEnded(); err != nil {
				return err
			}
			result, todo, err = s.look(ctx, found, mode)
			return err
		})
	}
	if err == nil {
		err = s.readAll(ctx, found, todo)
	}
	if err == nil {
		found.ended.Store(ended)
	}
	found.partial.Store(err != nil)

	end := Progress{Read: result.Read, Total: result.Read}
	if err != nil {
		end.Err = err.Error()
	}
	found.progress.Set(end)
	over(err)
	if err == nil {
		s.recheck()   // the look at the inbox may have come while this one wrote
		s.autoStart() // it is known now which books are there
	}
	return result, err
}

// Partial says whether folders lie in the library that are not in the
// catalogue yet, or nobody knows, as after a scan that failed: then no hint tells to move a book, as
// another one may lie in it.
func (s *Service) Partial(library string) bool {
	lib := s.shelves[library]
	return lib != nil && lib.partial.Load()
}

// ChangesEnded counts the changes of the library; none where nothing is changed.
func (l Library) ChangesEnded() (int64, error) {
	if l.Changes == nil {
		return 0, nil
	}
	return l.Changes.Ended()
}

// LastScan counts the scans of a library that have begun, and the changes the
// last one that ended with all read saw, see Library.ChangesEnded.
func (s *Service) LastScan(library string) (begun, ended int64) {
	lib := s.shelves[library]
	return lib.scans.Load(), lib.ended.Load()
}

// Unread says whether the catalogue of a library may lack a book, see unread.
func (s *Service) Unread(library string) (bool, error) { return s.shelves[library].unread() }

// unread says whether the catalogue may lack a book: not all is read, or a change
// ended since, by whom ever.
func (l *shelf) unread() (bool, error) {
	ended, err := l.ChangesEnded()
	return l.partial.Load() || ended != l.ended.Load(), err
}

// look compares the folders with the catalogue: it drops the books that are
// gone and returns the files of those to read.
func (s *Service) look(ctx context.Context, lib *shelf, mode model.Reading) (Result, map[string][]model.File, error) {
	if err := identify(lib); err != nil {
		return Result{}, nil, err
	}
	audio, bare, err := scan.List(ctx, lib.Folders, model.RootLibrary)
	shut, err := scan.Open(err)
	if err != nil {
		return Result{}, nil, err
	}
	before, err := lib.Books.Files()
	if err != nil {
		return Result{}, nil, err
	}
	now := gather(audio, bare)
	found := silent(lib.Name, now, audio, bare)
	maps.DeleteFunc(now, func(folder string, _ []model.File) bool { return lacksDisc(folder, shut) })
	kept, gone := unseen(before, now, shut)
	if len(now) == 0 && len(gone) > 0 {
		return Result{}, nil, errEmpty
	}
	if err := lib.keepShut(shut); err != nil {
		return Result{}, nil, err
	}
	again, unsure, err := s.again(lib)
	if err != nil {
		return Result{}, nil, err
	}

	todo, partial := map[string][]model.File{}, unsure
	for folder, list := range now {
		partial = partial || before[folder] == nil
		if mode == model.ReadAll || slices.Contains(again, folder) || !scan.Same(before[folder], list) {
			todo[folder] = list
		}
	}
	lib.silent.Store(&found) // before partial, which holds all until it is known
	lib.partial.Store(partial)
	return Result{Books: len(now) + kept, Read: len(todo), Gone: len(gone)}, todo, lib.Books.Drop(gone)
}

// identify makes sure the folder is not another than the one adopted. Unlike
// the music, a library with a name gets its mark by kontor adopt alone, so
// nothing is stored here; one that was never adopted is read all the same.
func identify(lib *shelf) error {
	found, err := scan.Mark(lib.Folders)
	if err != nil {
		return err
	}
	is, err := lib.Marks.Check(found)
	if err != nil {
		return err
	}
	if is == repos.LibraryOther {
		return errOther
	}
	return nil
}

// again names the books to read whether they changed or not: what could not
// be read may have been the network, and the program for chapters may be there
// by now. unsure says that some are not known to belong where they seem to, as
// the catalogue is older than BookSource.
func (s *Service) again(lib *shelf) (out []string, unsure bool, err error) {
	cards, err := lib.Books.Cards()
	if err != nil {
		return nil, false, err
	}
	for _, book := range cards {
		old := book.AuthorFrom == ""
		unsure = unsure || old
		if old || book.Said == nil || book.Again || (book.Unchaptered && s.chapters != nil) {
			out = append(out, book.Folder)
		}
	}
	return out, unsure, nil
}

// gather makes the books of the folders scan.List found. The files of a
// folder for a disc go to the book above, by their names below it:
//
//	Fog/desc.txt, Fog/CD1/1.mp3 ─► Fog: desc.txt, CD1/1.mp3
//
// Hidden files belong to no book: macOS leaves "._1.mp3" beside "1.mp3".
func gather(audio, bare map[string][]model.File) map[string][]model.File {
	out := map[string][]model.File{}
	for folder, list := range audio {
		if !sounds(list) {
			continue
		}
		book, below := folder, ""
		if above := path.Dir(folder); above != "." && IsDisc(path.Base(folder)) {
			book, below = above, path.Base(folder)
		}
		for _, file := range list {
			file.Name = path.Join(below, file.Name)
			out[book] = append(out[book], file)
		}
	}

	// A book all in discs has its texts and cover in a folder without audio.
	for folder := range out {
		if !sounds(audio[folder]) {
			out[folder] = slices.Concat(out[folder], audio[folder], bare[folder])
		}
		out[folder] = ofBook(out[folder])
	}
	return out
}

// ofBook leaves out the hidden files and sorts the others: what lies in the
// book itself goes before what its discs have.
func ofBook(list []model.File) []model.File {
	list = slices.DeleteFunc(list, Hidden)
	slices.SortFunc(list, func(a, b model.File) int {
		return cmp.Or(cmp.Compare(strings.Count(a.Name, "/"), strings.Count(b.Name, "/")), cmp.Compare(a.Name, b.Name))
	})
	return list
}

// sounds says whether one of the files is audio and not hidden.
func sounds(list []model.File) bool {
	return slices.ContainsFunc(list, func(f model.File) bool { return !Hidden(f) && scan.Music(f.Name) })
}

// Hidden leaves out a title with dots: "...und ewig.m4b".
func Hidden(file model.File) bool { return model.AppleDouble(file.Name) }

// readAll reads many books, several at once, and stores each as it is done.
func (s *Service) readAll(ctx context.Context, lib *shelf, todo map[string][]model.File) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	folders := make(chan string)
	go func() {
		defer close(folders)
		for folder := range todo {
			select {
			case folders <- folder:
			case <-ctx.Done():
				return
			}
		}
	}()

	var workers sync.WaitGroup
	lib.progress.Set(Progress{Running: true, Total: len(todo)})
	for range readers {
		workers.Go(func() {
			for folder := range folders {
				if err := s.store(ctx, lib, folder, todo[folder]); err != nil {
					cancel(err)
					return
				}
				lib.progress.Step()
			}
		})
	}
	workers.Wait()
	return context.Cause(ctx)
}

// store reads a book and puts it into the catalogue, unless it is gone by now.
func (s *Service) store(ctx context.Context, lib *shelf, folder string, list []model.File) error {
	place := model.Place{Root: model.RootLibrary, Rel: folder}
	book, err := s.read(ctx, lib, place, list)
	if err != nil {
		return err
	}
	there, err := scan.Exists(lib.Folders, place)
	if err != nil {
		return err
	}
	if !there {
		slog.Info("the book moved while it was read", "library", lib.Name, "folder", folder)
		return nil
	}
	return lib.Books.Put(book)
}

// Above yields the folders a folder lies in: "A/B" and "A" for "A/B/C".
// The library itself is none of them.
func Above(folder string) iter.Seq[string] {
	return func(yield func(string) bool) {
		for up := path.Dir(folder); up != "." && yield(up); {
			up = path.Dir(up)
		}
	}
}

// BadName says whether the folder or a file of a book has a name that is not UTF-8.
func BadName(book model.BookEntry) bool {
	return !utf8.ValidString(book.Folder) || slices.ContainsFunc(book.Files, func(f model.BookFile) bool { return !utf8.ValidString(f.Name) })
}
