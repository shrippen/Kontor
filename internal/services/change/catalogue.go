package change

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"path"
	"slices"

	"kontor/internal/checks"
	"kontor/internal/files/scan"
	"kontor/internal/model"
)

// manyFolders says whether a change may alter more folders than it names.
func manyFolders(change model.Change) bool { return change.Moves() || change.Removes() }

// albumFolders are the folders whose catalogue entry a change may alter: that
// it writes, that it replaces, and for a move or a removal every one a file
// leaves or gets to, as the discs of an album are entries of their own.
func albumFolders(change model.Change) []string {
	out := []string{change.Folder, change.Replaces}
	if !manyFolders(change) {
		return out
	}
	for _, step := range change.Steps {
		for _, place := range []model.Place{step.From, step.To} {
			if place.Root == model.RootLibrary {
				out = append(out, path.Dir(place.Rel))
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// entries reads what the catalogue is to say of the folders, nil for one that
// is gone. One that cannot be read is left out: the catalogue keeps what it
// has of it, and the next scan tells. "" is no folder.
func (s *Service) entries(folders ...string) (map[string]*model.Entry, error) {
	out := map[string]*model.Entry{}
	var unread []error
	for _, folder := range folders {
		if folder == "" {
			continue
		}
		entry, err := s.entry(folder)
		if err != nil {
			unread = append(unread, fmt.Errorf("%s: %w", folder, err))
			continue
		}
		out[folder] = entry
	}
	return out, errors.Join(unread...)
}

// entry reads the catalogue entry of a folder from its files, with its cover;
// nil if gone. A cover that cannot be read is read by the next scan.
func (s *Service) entry(folder string) (*model.Entry, error) {
	found, err := scan.Here(s.folders, model.Place{Root: model.RootLibrary, Rel: folder})
	if errors.Is(err, fs.ErrNotExist) || (err == nil && len(found.Tracks) == 0) {
		// Unless all of the library is gone: its disk may only not be mounted.
		return nil, s.identify()
	}
	if err != nil {
		return nil, err
	}
	entry := checks.Entry(found)
	if entry.Cover, err = scan.AlbumCover(s.folders, entry); err != nil {
		slog.Warn("cover", "folder", folder, "err", err)
	}
	return &entry, nil
}

// keepSound tells the catalogue that a change of tags, or its undo, left the
// sound as it was, so the prints of the files need not be taken again (Z-06):
//
//	library/A/1.flac ─► trash (the file as it was) ─► library/A/1.flac (tagged)
//
// The file now in the trash still has the size and time its print was taken
// of; no file is read. A failure only means the print is taken again.
func (s *Service) keepSound(change model.Change) {
	if change.Kind == model.ChangeUndo {
		undone, err := s.changes.Get(change.Undoes)
		if err != nil {
			slog.Warn("keep the fingerprints", "change", change.ID, "err", err)
			return
		}
		change.Kind = undone.Kind
	}
	if change.Kind != model.ChangeEdit {
		return
	}

	for _, step := range change.Steps {
		if step.From.Root != model.RootLibrary || step.To.Root != model.RootTrash {
			continue
		}
		was, err := scan.Stat(s.folders, step.To)
		if err == nil {
			err = s.changes.CarryPrint(step.From.Rel, was)
		}
		if err != nil {
			slog.Warn("keep the fingerprint", "file", step.From.Rel, "err", err)
		}
	}
}
