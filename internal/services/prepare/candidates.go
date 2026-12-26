package prepare

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"

	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/model"
	"kontor/internal/wrkit"
)

// ErrNoNames means MusicBrainz cannot be asked for the folder; the owner
// can still name a release.
var ErrNoNames = errors.New("the tags name no album or no artist")

// candidates asks MusicBrainz for the releases linked to the folder's
// source, then for those of the names in its tags. An address MusicBrainz
// refuses costs only its own releases. unread says why source could not be
// read; it counts once the search asks for releases, not before.
func (p *Planner) candidates(ctx context.Context, folder string, source string, unread error, query model.Query, fresh Freshness) ([]model.Candidate, error) {
	if unread != nil {
		return nil, unread
	}
	var out []model.Candidate
	var err error
	if source != "" {
		out, err = p.linked(ctx, source, fresh)
		if errors.Is(err, musicbrainz.ErrRefused) {
			slog.Warn("look up the source of an inbox folder", "folder", folder, "err", err)
			err = nil
		}
		if err != nil {
			return nil, err
		}
	}
	if strings.TrimSpace(query.Artist) == "" || strings.TrimSpace(query.Album) == "" {
		if len(out) == 0 {
			return nil, &folderError{ErrNoNames}
		}
		return out, nil
	}

	named, err := p.releases(ctx, query, fresh)
	if err != nil {
		return nil, err
	}
	// Those of the source first: among equals the order stays. Of a twin the
	// named one tells more (label, format).
	for _, c := range named {
		at := slices.IndexFunc(out, func(l model.Candidate) bool { return l.ReleaseID == c.ReleaseID })
		if at < 0 {
			out = append(out, c)
			continue
		}
		out[at] = c
	}
	return out, nil
}

// WithNames gives a release the names of its artist an import writes: as the
// album artist and as credited. The library may have the album under either.
func WithNames(c model.Candidate, written model.Tags) model.Candidate {
	for _, tag := range []string{model.TagAlbumArtist, model.TagAlbumArtistCredit} {
		name := wrkit.Get(written, tag)
		if c.Artist == "" {
			c.Artist = name
		}
		if c.OtherArtist == "" && name != c.Artist {
			c.OtherArtist = name
		}
	}
	return c
}

// completed fills what the link to a release does not tell.
func completed(c model.Candidate, release model.Release) model.Candidate {
	if len(release.Tracks) > 0 {
		c = WithNames(c, release.Tracks[0].Tags)
		// English tags no longer name the original if the release is credited in English.
		c = WithNames(c, wrkit.OriginalArtists(release).Tracks[0].Tags)
	}
	if c.Tracks == 0 {
		c.Tracks = len(release.Tracks)
	}
	if c.ByFingerprint && len(release.Tracks) > 0 {
		c = described(c, release.Tracks[0].Tags)
	}
	return c
}
