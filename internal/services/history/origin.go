package history

import "kontor/internal/model"

// Origin is how an album of the music came in (#291). The zero one means
// nothing was recorded.
type Origin struct {
	Import model.Change // the import that brought it, without its steps
	Report *model.ImportReport
	Edited bool // its tags were changed since
}

// OriginOf tells how the album in folder came in.
func (s *Service) OriginOf(folder string) (Origin, error) {
	id, err := s.log.ImportOf(folder)
	if err != nil || id == 0 {
		return Origin{}, err
	}
	report, err := s.log.Report(id)
	if err != nil || report == nil {
		return Origin{}, err
	}
	out := Origin{Report: report}
	if out.Import, err = s.log.Get(id); err != nil {
		return Origin{}, err
	}
	out.Edited, err = s.log.EditedSince(folder, id)
	return out, err
}
