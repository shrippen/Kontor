package change

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"

	"kontor/internal/checks"
	"kontor/internal/files/scan"
	"kontor/internal/model"
)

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
