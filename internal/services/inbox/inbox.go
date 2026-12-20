// Package inbox takes folders from the inbox into the library.
package inbox

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/files"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/paths"
	"kontor/internal/plan"
	"kontor/internal/services/change"
)

// ErrCount means folder and release differ in their number of tracks.
var ErrCount = errors.New("number of tracks differs")

// ErrEmpty means the folder holds no audio file.
var ErrEmpty = errors.New("no audio files")

// Service previews imports.
type Service struct {
	folders files.Folders
	mb      *musicbrainz.Client
	changes *change.Service
	rules   Rules
}

// Rules are the owner's, from the settings.
type Rules struct {
	Paths *paths.Rules
	Tags  plan.TagRules
}

// New returns the service.
func New(folders files.Folders, mb *musicbrainz.Client, changes *change.Service, rules Rules) *Service {
	return &Service{folders: folders, mb: mb, changes: changes, rules: rules}
}

// Preview is what an import would do.
type Preview struct {
	Change model.Change
	Others []string // files in the folder that would not come along
}

// Preview plans the import of an inbox folder as a MusicBrainz release.
// Without a release the album keeps the tags it has.
func (s *Service) Preview(ctx context.Context, folder, releaseID string) (Preview, error) {
	found, err := scan.Folder(s.folders, model.Place{Root: model.RootInbox, Rel: folder})
	if err != nil {
		return Preview{}, err
	}
	if len(found.Tracks) == 0 {
		return Preview{}, fmt.Errorf("%w: %s", ErrEmpty, folder)
	}
	sortTracks(found.Tracks)

	release, err := s.proposal(ctx, found, releaseID)
	if err != nil {
		return Preview{}, err
	}
	if len(release.Tracks) != len(found.Tracks) {
		return Preview{}, fmt.Errorf("%w: folder %d, release %d", ErrCount, len(found.Tracks), len(release.Tracks))
	}

	wishes := make([]plan.Wish, 0, len(found.Tracks))
	for i, track := range found.Tracks {
		want := s.rules.Tags.Wish(track.Tags, release.Tracks[i].Tags)
		path, err := s.rules.Paths.Track(plan.Merge(track.Tags, want), filepath.Ext(track.Place.Rel))
		if err != nil {
			return Preview{}, fmt.Errorf("%s: %w", track.Place, err)
		}
		wishes = append(wishes, plan.Wish{Track: track, Path: path, Tags: want})
	}

	planned, err := plan.Import(filepath.Base(folder), wishes)
	if err != nil {
		return Preview{}, err
	}
	planned, err = s.changes.Preview(planned)
	return Preview{Change: planned, Others: found.Others}, err
}

// proposal asks MusicBrainz, or lets the album propose its own tags.
func (s *Service) proposal(ctx context.Context, found model.Folder, releaseID string) (model.Release, error) {
	if releaseID != "" {
		return s.mb.Release(ctx, releaseID)
	}
	return model.Release{Tracks: make([]model.ReleaseTrack, len(found.Tracks))}, nil
}

// sortTracks puts the files in playing order: disc, track, then name.
func sortTracks(tracks []model.Track) {
	slices.SortFunc(tracks, func(a, b model.Track) int {
		return cmp.Or(
			cmp.Compare(paths.Number(a.Tags, model.TagDisc), paths.Number(b.Tags, model.TagDisc)),
			cmp.Compare(paths.Number(a.Tags, model.TagTrack), paths.Number(b.Tags, model.TagTrack)),
			strings.Compare(a.Place.Rel, b.Place.Rel),
		)
	})
}
