package inbox

import (
	"context"
	"fmt"

	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/model"
	"kontor/internal/services/prepare"
)

// Preview plans the import of an inbox folder as a MusicBrainz release.
// Without a release the album keeps the tags it has. origin says who asked.
func (s *Service) Preview(ctx context.Context, folder, releaseID string, origin model.ChangeOrigin) (prepare.Preview, error) {
	return s.planImport(ctx, folder, releaseID, origin, prepare.PreviewAdd, "")
}

// look searches for a folder with the source stored for it.
func (s *Service) look(ctx context.Context, folder string, fresh prepare.Freshness) ([]model.Candidate, prepare.Seen, error) {
	source, unread := s.pageOf(folder)
	return s.prep.Look(ctx, folder, source, unread, fresh)
}

// Search finds the releases an inbox folder may be, by the album artist
// (else the artist), the album and the number of its tracks, and by the page
// it comes from (W-02), best match
// with the folder's tags first. Nothing changes.
func (s *Service) Search(ctx context.Context, folder string) ([]model.Candidate, error) {
	candidates, _, err := s.look(ctx, folder, prepare.AskAnew)
	return candidates, err
}

// PreviewJoin is Preview that copies only the tracks the album lacks, the
// one the page of the inbox names for the folder, into its folder (E-10).
// For the owner, with the conditions of PreviewReplace.
func (s *Service) PreviewJoin(ctx context.Context, folder, releaseID string) (prepare.Preview, error) {
	return s.previewThere(ctx, folder, releaseID, prepare.PreviewJoin)
}

// PreviewReplace is Preview that replaces the album the page of the inbox
// names for the folder, for the owner. The folder needs a stored search,
// which the running server makes. An empty release is the one the page
// names; another is refused (ErrNoThere).
func (s *Service) PreviewReplace(ctx context.Context, folder, releaseID string) (prepare.Preview, error) {
	return s.previewThere(ctx, folder, releaseID, prepare.PreviewReplace)
}

// previewThere is a preview of the owner that does something with the
// album the page names for the folder.
func (s *Service) previewThere(ctx context.Context, folder, releaseID string, mode prepare.PreviewMode) (prepare.Preview, error) {
	if _, err := s.known(folder); err != nil {
		return prepare.Preview{}, fmt.Errorf("%w: kontor serve searches the inbox folders, try again once it has", err)
	}
	there, err := s.thereOf(folder)
	if err != nil {
		return prepare.Preview{}, err
	}
	if there == nil {
		return prepare.Preview{}, prepare.ErrNoThere
	}

	if releaseID == "" {
		releaseID = there.Release
	}
	if id, ok := musicbrainz.ReleaseID(releaseID); !ok || id != there.Release {
		return prepare.Preview{}, fmt.Errorf("%w: the page names release %s", prepare.ErrNoThere, there.Release)
	}
	return s.planImport(ctx, folder, there.Release, model.OriginOwner, mode, there.Folder)
}

// confirm makes sure the album the page names for the folder now is old,
// the one the owner saw and asked to replace or complete, as the release
// release; no other is touched.
func (s *Service) confirm(folder, old, release string) error {
	there, err := s.thereOf(folder)
	if err != nil {
		return err
	}
	if there == nil || there.Folder != old {
		return prepare.ErrNoThere
	}
	if there.Release != release {
		return fmt.Errorf("%w: the page names release %s", prepare.ErrNoThere, there.Release)
	}
	return nil
}

// thereOf is the album of the library an import of the folder may replace
// or complete, as the page of the inbox shows it. Nil for a bootleg: the
// page only warns of its album, it is no release of that one.
func (s *Service) thereOf(folder string) (*There, error) {
	if prepare.IsBootleg(folder) {
		return nil, nil
	}
	f, err := s.known(folder)
	if err != nil {
		return nil, err
	}
	r := Result{Found: f}
	if _, r.Import, err = s.changes.Tried(folder); err != nil {
		return nil, err
	}
	pairs, err := s.matches.Pairings()
	if err != nil {
		return nil, err
	}
	held(&r, pairs)
	planned, err := s.offer(&r)
	if err != nil {
		return nil, err
	}
	cat, err := s.read([]asked{{r, planned}})
	if err != nil {
		return nil, err
	}
	return thereIn(r, planned, cat), nil
}
