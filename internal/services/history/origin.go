package history

import (
	"errors"
	"log/slog"

	"kontor/internal/model"
	"kontor/internal/repos"
)

// Origin is how an album of the music came in (#291). The zero one means
// nothing was recorded.
type Origin struct {
	Import     model.Change // the import that brought it, without its steps
	Report     *model.ImportReport
	Edited     bool // its tags were changed since
	Unreadable bool // there is a report that cannot be read
}

// OriginOf tells how the album in folder came in. It is read on its own, not
// with the list of changes.
func (s *Service) OriginOf(folder string) (Origin, error) {
	id, err := s.log.ImportOf(folder)
	if err != nil || id == 0 {
		return Origin{}, err
	}
	report, err := s.log.Report(id)
	if errors.Is(err, repos.ErrReport) {
		// Only the section is lost, not the page of the album.
		slog.Warn("read how an album came in", "folder", folder, "err", err)
		return Origin{Unreadable: true}, nil
	}
	if err != nil || report == nil {
		return Origin{}, err
	}
	out := Origin{Report: report}
	if out.Import, err = s.log.Head(id); err != nil {
		return Origin{}, err
	}
	out.Edited, err = s.log.EditedSince(folder, id)
	return out, err
}
