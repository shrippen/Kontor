package change

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"path"
	"slices"
	"strings"

	"kontor/internal/files/scan"
	"kontor/internal/model"
)

var (
	// errBackupAway means the mark of a change is not in backup.
	errBackupAway = errors.New("backup is not the folder this change began in; is it mounted?")
	// errUnmarked means the lasting mark is not in backup.
	errUnmarked = errors.New("backup lacks the file Kontor knows it by; is it mounted?")
)

// backupMarks are the marks of the writer for changes that retire, see
// apply.Writer.MarkOpen.
type backupMarks interface {
	MarkBackup() (laid bool, err error)
	UnmarkBackup() error
	MarkedBackup() (mark string, marked bool, err error)
	MarkOpen(id int64) error
	MarkedOpen(id int64) (mark string, marked bool, err error)
	Unmark(id int64) error
	OpenMarks() ([]int64, error)
}

// knownBackup makes sure backup has its lasting mark.
func (s *Service) knownBackup() error {
	mark, marked, err := s.writer.MarkedBackup()
	if err != nil || marked {
		return err
	}
	// Retired before there was such a mark, or it was removed by hand.
	return fmt.Errorf("%w Moving an original to the trash lays it anew. Or, only if this is the folder of the originals, make the empty file %s", errUnmarked, mark)
}

// ready lays or asks for the lasting mark before a change that retires writes in
// backup. What goes was just found there as previewed, which is taken to mean
// that the disk is there; it does not if another program put those files into an
// empty mount point. What comes back has nothing there to tell it by.
func (s *Service) ready(change model.Change) error {
	if change.Kind == model.ChangeUndo {
		return s.knownBackup()
	}
	laid, err := s.writer.MarkBackup()
	if !laid {
		return err
	}

	// The disk may have gone since the files were looked at: a mark left in its
	// empty mount point would vouch for that for good.
	if err == nil {
		err = s.vacantRetire(change)
	}
	if err != nil {
		return errors.Join(err, s.writer.UnmarkBackup())
	}
	return nil
}

// markBackup lays the marks of a change that retires, before it counts as begun:
// an open one has had them. Marks left of changes that are over go.
func (s *Service) markBackup(change model.Change) error {
	if !change.Retires() {
		return nil
	}
	if err := s.ready(change); err != nil {
		return err
	}
	ids, err := s.writer.OpenMarks()
	if err != nil {
		return err
	}
	for _, id := range ids {
		// Of any library, as they share backup; an unknown number stays.
		other, err := s.changes.Get(id)
		if err == nil && !other.State.Open() {
			s.unmarkBackup(other)
		}
	}
	return s.writer.MarkOpen(change.ID)
}

// sameBackup makes sure backup is the folder an open change began in: in another
// one, such as an empty mount point, its files would seem lost, and those in
// the trash would go back to the wrong place. Then nothing is touched.
func (s *Service) sameBackup(change model.Change) error {
	if !change.Retires() {
		return nil
	}
	mark, marked, err := s.writer.MarkedOpen(change.ID)
	if err == nil && !marked {
		// A mark removed by hand: the owner can make it anew.
		err = fmt.Errorf("%w Only if your other files are in that folder: make its lost mark anew, the empty file %s", errBackupAway, mark)
	}
	if err == nil {
		err = s.knownBackup()
	}
	if err != nil {
		return fmt.Errorf("change %d: %w", change.ID, err)
	}
	return nil
}

// unmarkBackup removes the mark of a change that is over. One that stays harms
// nothing: the next change that retires removes it.
func (s *Service) unmarkBackup(change model.Change) {
	if !change.Retires() {
		return
	}
	if err := s.writer.Unmark(change.ID); err != nil {
		slog.Warn("the mark in backup stays", "change", change.ID, "err", err)
	}
}

// leftOfEntry makes sure retiring left no file in the entry: one that came since
// vacantRetire looked, while Kontor moved the others, would stay there alone.
func (s *Service) leftOfEntry(change model.Change) error {
	if change.Kind == model.ChangeUndo {
		return nil
	}
	place := model.Place{Root: model.RootBackup, Rel: entryOf(change)}
	names, err := scan.Every(s.folders, place)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("%w: %s: %w", ErrChanged, place, err)
	}
	if len(names) > 0 {
		return fmt.Errorf("%w: %s came into %s", ErrChanged, names[0], place)
	}
	return nil
}

// entryOf is the entry of backup a change retires.
func entryOf(change model.Change) string {
	return strings.TrimPrefix(change.Folder, model.Place{Root: model.RootBackup}.String())
}

// vacantRetire makes sure an entry of backup holds exactly the files the change
// takes, so none stays behind unseen; for the undo, that no file is there.
func (s *Service) vacantRetire(change model.Change) error {
	entry := entryOf(change)
	place := model.Place{Root: model.RootBackup, Rel: entry}
	if change.Kind == model.ChangeUndo {
		return s.unoccupied([]model.Place{place})
	}

	// Every, not Names: it refuses a link, also as the folder itself.
	names, err := scan.Every(s.folders, place)
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%w: %s is gone", ErrChanged, place)
	}
	if err != nil {
		return fmt.Errorf("%s: %w", place, err)
	}
	planned := make([]string, 0, len(change.Steps))
	for _, step := range change.Steps {
		// A loose file is "." below itself.
		name := "."
		if step.From.Rel != entry {
			name = strings.TrimPrefix(step.From.Rel, path.Clean(entry)+"/")
		}
		planned = append(planned, name)
	}
	slices.Sort(names)
	slices.Sort(planned)
	if !slices.Equal(names, planned) {
		return fmt.Errorf("%w: the files of %s differ from the preview", ErrChanged, place)
	}
	return nil
}
