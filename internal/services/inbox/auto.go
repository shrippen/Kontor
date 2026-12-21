package inbox

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"strings"

	"kontor/internal/match"
	"kontor/internal/model"
)

// autoLane is the inbox folder whose sure albums import themselves (E-01).
const autoLane = "auto"

// ImportSure imports each album in auto whose best release is sure, as
// that release, once: a folder imported before, whose import failed or
// was undone, waits for the owner. The folder stays in the inbox, marked as stored
// (LASTENHEFT O-7). A failure of one album is logged and does not stop
// the others.
func (s *Service) ImportSure(ctx context.Context) error {
	found, err := s.matches.All()
	if err != nil {
		return err
	}
	for _, folder := range slices.Sorted(maps.Keys(found)) {
		best, ok := sure(found[folder])
		if !strings.HasPrefix(folder, autoLane+"/") || !ok {
			continue
		}
		id, _, err := s.changes.Tried(folder)
		if err != nil {
			return err
		}
		if id != 0 {
			continue
		}

		if err := s.importAs(ctx, folder, best.ReleaseID); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			slog.Warn("import a sure album", "folder", folder, "release", best.ReleaseID, "err", err)
			continue
		}
		slog.Info("album imported", "folder", folder, "release", best.ReleaseID)
	}
	return nil
}

// sure returns the best release of a search if it is sure.
func sure(f model.Found) (model.Candidate, bool) {
	if len(f.Candidates) == 0 || f.Candidates[0].Unscored != "" {
		return model.Candidate{}, false
	}
	return f.Candidates[0], match.Sure(f.Candidates[0].Match)
}

// importAs plans the import of a folder as a release and carries it out.
func (s *Service) importAs(ctx context.Context, folder, releaseID string) error {
	p, err := s.Preview(ctx, folder, releaseID)
	if err != nil {
		return err
	}
	return s.changes.Apply(p.Change.ID)
}
