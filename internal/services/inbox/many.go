package inbox

import (
	"errors"
	"slices"

	"kontor/internal/services/prepare"
)

// skips says whether an ask for one folder of many is left out instead of
// failing the rest.
func skips(err error) bool {
	for _, e := range []error{ErrNoFolder, ErrNoRelease, ErrBootleg, ErrNoPlan, ErrNoShelve, ErrFull} {
		if errors.Is(err, e) {
			return true
		}
	}
	return false
}

// askEach asks for every folder once and counts the ones taken and skipped.
// Any other failure stops it.
func (s *Service) askEach(folders []string, ask func(folder string) error) (taken, skipped int, err error) {
	for _, folder := range distinct(folders) {
		err := ask(folder)
		if skips(err) {
			if errors.Is(err, ErrFull) {
				s.fulls.Add(1)
			}
			skipped++
			continue
		}
		if err != nil {
			return taken, skipped, err
		}
		taken++
	}
	return taken, skipped, nil
}

// Plan is a folder with the preview the owner saw of it (0: none).
type Plan struct {
	Folder string
	ID     int64
}

// AskPreviews queues the preview of each folder as its best release (from
// bootleg: as it is), as the button of one folder does. A folder that
// cannot be asked, has a preview already (the owner may have chosen it by
// hand) or finds the queue full, is skipped and counted.
func (s *Service) AskPreviews(folders []string) (taken, skipped int, err error) {
	if !s.Writes() {
		return 0, 0, ErrReadOnly
	}
	return s.askEach(folders, s.askBest)
}

// askBest queues the preview of a folder as the search's best release.
func (s *Service) askBest(folder string) error {
	f, err := s.known(folder)
	if err != nil {
		return err
	}
	_, state, err := s.changes.Tried(folder)
	if err != nil {
		return err
	}
	planned, err := s.changes.Planned(folder)
	if err != nil {
		return err
	}
	// A stale preview may be replaced; a current one was the owner's choice.
	if !askable(state) || (planned.ID != 0 && !s.isStale(f, previewOf(planned))) {
		return ErrNoPlan
	}
	if prepare.IsBootleg(folder) || len(f.Candidates) == 0 {
		return s.AskPreview(folder, "", prepare.PreviewAdd, "")
	}
	return s.AskPreview(folder, f.Candidates[0].ReleaseID, prepare.PreviewAdd, "")
}

// AskStores queues the import of each folder's preview the owner saw, as
// the button of one folder does: AskStore refuses one that is not the
// newest, or is stale. A folder with no such preview, or that finds the
// queue full, is skipped and counted.
func (s *Service) AskStores(plans []Plan) (taken, skipped int, err error) {
	if !s.Writes() {
		return 0, 0, ErrReadOnly
	}
	seen := map[string]int64{}
	folders := make([]string, 0, len(plans))
	for _, p := range plans {
		if _, ok := seen[p.Folder]; !ok {
			seen[p.Folder] = p.ID
			folders = append(folders, p.Folder)
		}
	}
	return s.askEach(folders, func(folder string) error { return s.AskStore(folder, seen[folder]) })
}

// Fulls counts what the queue's limit left out of requests for many: a page
// that sees it grow with its request can say so.
func (s *Service) Fulls() int64 { return s.fulls.Load() }

// distinct is the folders in order, each once.
func distinct(folders []string) []string {
	out := make([]string, 0, len(folders))
	for _, f := range folders {
		if !slices.Contains(out, f) {
			out = append(out, f)
		}
	}
	return out
}
