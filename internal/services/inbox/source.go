package inbox

import (
	"context"
	"errors"
	"net/url"
	"path"
	"strings"

	"kontor/internal/model"
	"kontor/internal/wrkit"
)

// ErrSource means a text is no address of a web page.
var ErrSource = errors.New("not the address of a web page (https://…)")

// longestSource is the most letters an address may have.
const longestSource = 2000

// Come is where an album of the inbox comes from.
type Come struct{ URL, Host string }

// SetSource keeps the page an album comes from and queues a search, which
// looks for it in MusicBrainz too (W-02). An empty address forgets it, and
// nothing is searched. The files stay as they are.
func (s *Service) SetSource(folder, address string) error {
	if !s.Writes() {
		return ErrReadOnly
	}
	if _, err := s.known(folder); err != nil {
		return err
	}
	if isBootleg(folder) {
		return ErrNoRelease
	}
	address = strings.TrimSpace(address)
	if address == "" {
		return s.matches.SetSource(path.Base(folder), "")
	}
	if !isPage(address) {
		return ErrSource
	}
	if err := s.matches.SetSource(path.Base(folder), address); err != nil {
		return err
	}
	return s.askSearch(folder)
}

// isPage says whether a text is the address of a web page. One with a
// password is refused: it would be stored and sent to MusicBrainz.
func isPage(text string) bool {
	link, err := url.Parse(text)
	return err == nil && len(text) <= longestSource && (link.Scheme == "https" || link.Scheme == "http") && link.Host != "" && link.User == nil
}

// comeFrom is the source of a folder among all, for the page.
func comeFrom(sources map[string]string, folder string) Come {
	address := sources[path.Base(folder)]
	link, err := url.Parse(address)
	if err != nil {
		return Come{}
	}
	return Come{URL: address, Host: link.Host}
}

// candidates asks MusicBrainz for the releases linked to the folder's
// source, then for those of the names in its tags.
func (s *Service) candidates(ctx context.Context, folder string, query model.Query, fresh freshness) ([]model.Candidate, error) {
	sources, err := s.matches.Sources()
	if err != nil {
		return nil, err
	}
	var out []model.Candidate
	if address := sources[path.Base(folder)]; address != "" {
		if out, err = s.linked(ctx, address, fresh); err != nil {
			return nil, err
		}
	}
	if strings.TrimSpace(query.Artist) == "" || strings.TrimSpace(query.Album) == "" {
		if len(out) == 0 {
			return nil, &folderError{errNoNames}
		}
		return out, nil
	}

	named, err := s.releases(ctx, query, fresh)
	if err != nil {
		return nil, err
	}
	// The named ones know more (label, format), so they win over a twin.
	known := map[string]bool{}
	for _, c := range named {
		known[c.ReleaseID] = true
	}
	for _, c := range out {
		if !known[c.ReleaseID] {
			named = append(named, c)
		}
	}
	return named, nil
}

// completed fills what the link to a release does not tell.
func completed(c model.Candidate, release model.Release) model.Candidate {
	if c.Artist == "" && len(release.Tracks) > 0 {
		c.Artist = wrkit.Get(release.Tracks[0].Tags, model.TagAlbumArtist)
	}
	if c.Tracks == 0 {
		c.Tracks = len(release.Tracks)
	}
	return c
}
