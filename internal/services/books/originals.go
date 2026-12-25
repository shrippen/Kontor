package books

import (
	"context"
	"errors"
	"path"
	"slices"
	"sync"

	"kontor/internal/files"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/repos"
)

// ErrNoBackup means kontor.yaml names no folder of originals.
var ErrNoBackup = errors.New("no folder of originals")

// errNoneLeft means that backup lost at once all the originals that are known,
// and not by Kontor: another disk, or one not mounted, in its place.
var errNoneLeft = errors.New("none of the known originals is in backup; is it mounted?")

// backup is the folder of the originals and its catalogue.
type backup struct {
	store   *repos.Originals
	folders files.Folders
	turn    sync.Mutex // one scan at a time
}

// UseOriginals has the originals in backup read and matched with the books.
func (s *Service) UseOriginals(store *repos.Originals, folders files.Folders) {
	s.backup = &backup{store: store, folders: folders}
}

// ScanOriginals reads every original that is new, has changed or could not be
// read, drops those that are gone and returns how many it read. It writes to no
// file. Stopped halfway, the next goes on from there. An error and no change if
// all that was known is gone at once, see stillThere.
func (s *Service) ScanOriginals(ctx context.Context) (read int, err error) {
	if s.backup == nil {
		return 0, ErrNoBackup
	}
	s.backup.turn.Lock()
	defer s.backup.turn.Unlock()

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
	before := map[string]model.Original{}
	for _, one := range stored {
		before[one.Name] = one
	}

	for _, one := range now {
		known, ok := before[one.Name]
		delete(before, one.Name)
		if ok && unchanged(known, one) {
			continue
		}
		if err := ctx.Err(); err != nil {
			return read, err
		}
		if one, err = s.backup.read(one); err != nil {
			return read, err
		}
		if err := s.backup.store.Put(one); err != nil {
			return read, err
		}
		read++
	}

	var gone []string
	for name := range before {
		gone = append(gone, name)
	}
	return read, s.backup.store.Drop(gone)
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
	return same && !broken && scan.Same(filesOfOriginal(known), filesOfOriginal(now))
}

func filesOfOriginal(one model.Original) (out []model.File) {
	for _, file := range one.Files {
		out = append(out, file.File)
	}
	return out
}

// isSound says whether a file of an original is one of its audio files; macOS
// leaves "._1.mp3" beside "1.mp3".
func isSound(file model.File) bool { return !hidden(file) && scan.Music(file.Name) }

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
	inOrder(found.Tracks)

	one.Files = nil
	for _, track := range found.Tracks {
		name := below(found, track)
		file := model.OriginalFile{
			File:   model.File{Name: name, Size: track.Size, Changed: track.Changed},
			Length: track.Length, Said: saidBy(track), Problem: track.Problem,
		}
		if readable(track) {
			if file.Estimated, err = scan.Estimated(b.folders, track.Place); err != nil {
				file.Problem = err.Error()
			}
		}
		one.Files = append(one.Files, file)
	}
	for _, file := range rest {
		one.Files = append(one.Files, model.OriginalFile{File: file})
	}
	return one, nil
}

// Originals says of each original of the last scan which book of which library
// it is the source of. It reads the database alone.
func (s *Service) Originals() ([]Match, error) {
	if s.backup == nil {
		return nil, ErrNoBackup
	}
	stored, err := s.backup.store.All()
	if err != nil {
		return nil, err
	}

	var books []shelved
	all := allRead
	for _, name := range s.names {
		lib := s.shelves[name]
		unread, err := lib.unread()
		if err != nil {
			return nil, err
		}
		shut, err := lib.Books.Shut()
		if err != nil {
			return nil, err
		}
		if unread || len(shut.Told()) > 0 {
			all = someRead
		}

		cards, err := lib.Books.Cards()
		if err != nil {
			return nil, err
		}
		chapters, err := lib.Books.ChapterStarts()
		if err != nil {
			return nil, err
		}
		for _, card := range cards {
			books = append(books, shelved{library: name, card: card, chapters: chapters[card.Folder]})
		}
	}
	slices.SortFunc(books, func(a, b shelved) int {
		return byName(path.Join(a.library, a.card.Folder), path.Join(b.library, b.card.Folder))
	})

	return match(stored, books, all), nil
}
