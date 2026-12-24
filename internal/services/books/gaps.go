package books

import (
	"slices"

	"kontor/internal/model"
)

// Gaps says what of a library is not known, by the last scan, the one that runs
// and the last run of changes. No folder is touched.
func (s *Service) Gaps(library string) (model.Gaps, error) {
	lib, err := s.shelf(library)
	if err != nil {
		return model.Gaps{}, err
	}

	// First, so a scan that ends meanwhile does not vouch for older rows. The run
	// before partial: a scan that fails sets partial, then ends Stale.
	fix, err := s.Fixing(library)
	if err != nil {
		return model.Gaps{}, err
	}
	out := model.Gaps{Partial: lib.partial.Load(), Behind: fix.Running || fix.Stale}
	shut, err := lib.Books.Shut()
	if err != nil {
		return model.Gaps{}, err
	}
	out.Shut = shut.Told()

	cards, err := lib.Books.Cards()
	if err != nil {
		return model.Gaps{}, err
	}
	for _, book := range cards {
		if book.Again {
			out.Unread = append(out.Unread, book.Folder)
		}
	}
	slices.Sort(out.Unread)
	return out, nil
}
