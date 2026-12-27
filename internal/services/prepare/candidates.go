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
		for i := range out {
			out[i].BySource = true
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
		c.BySource = out[at].BySource
		out[at] = c
	}
	return out, nil
}

// WithNames gives a release the names of its artist an import writes: as the
// album artist and as credited. The library may have the album under either.
func WithNames(c model.Candidate, written model.Tags) model.Candidate {
	for _, tag := range []string{model.TagAlbumArtist, model.TagAlbumArtistCredit} {
		c = withName(c, wrkit.Get(written, tag))
	}
	return c
}

// withName adds a name of the artist a release does not have yet.
func withName(c model.Candidate, name string) model.Candidate {
	switch {
	case name == "" || name == c.Artist || name == c.OtherArtist || slices.Contains(strings.Split(c.MoreArtists, "\n"), name):
	case c.Artist == "":
		c.Artist = name
	case c.OtherArtist == "":
		c.OtherArtist = name
	default:
		c.MoreArtists = strings.TrimPrefix(c.MoreArtists+"\n"+name, "\n")
	}
	return c
}

// completed fills what the link to a release does not tell.
func completed(c model.Candidate, release model.Release) model.Candidate {
	if len(release.Tracks) > 0 {
		c = WithNames(c, release.Tracks[0].Tags)
		// The library may have it as another rule writes it.
		for _, name := range wrkit.AlbumArtistNames(release) {
			c = withName(c, name)
		}
	}
	if c.Tracks == 0 {
		c.Tracks = len(release.Tracks)
	}
	if c.ByFingerprint && len(release.Tracks) > 0 {
		c = described(c, release.Tracks[0].Tags)
	}
	return c
}
