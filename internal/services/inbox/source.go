package inbox

import (
	"context"
	"errors"
	"log/slog"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"

	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/model"
	"kontor/internal/wrkit"
)

// ErrSource means a text is no address of a web page.
var ErrSource = errors.New("not the address of a web page (https://…)")

// longestSource is the most letters an address may have.
const longestSource = 500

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

	sources, err := s.matches.Sources()
	if err != nil {
		return err
	}
	name := path.Base(folder)
	if err := s.matches.SetSource(name, withoutKeys(address)); err != nil {
		return err
	}
	// The owner sees only the failure, so nothing is to be kept then.
	if err := s.askSearch(folder); err != nil {
		return errors.Join(err, s.matches.SetSource(name, sources[name]))
	}
	return nil
}

// withoutKeys keeps of what follows the "?" only the numbers, which name an
// album: ".../item?id=12&token=x#top" is ".../item?id=12". The rest may be
// a key to a download, and the address is stored and sent to MusicBrainz.
func withoutKeys(address string) string {
	address, _, _ = strings.Cut(address, "#")
	page, query, _ := strings.Cut(address, "?")
	var kept []string
	for _, part := range strings.Split(query, "&") {
		if _, value, _ := strings.Cut(part, "="); number.MatchString(value) {
			kept = append(kept, part)
		}
	}
	if len(kept) == 0 {
		return page
	}
	return page + "?" + strings.Join(kept, "&")
}

// number is an album's number at a shop.
var number = regexp.MustCompile(`^[0-9]{1,15}$`)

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
// source, then for those of the names in its tags. An address MusicBrainz
// refuses costs only its own releases.
func (s *Service) candidates(ctx context.Context, folder string, query model.Query, fresh freshness) ([]model.Candidate, error) {
	sources, err := s.matches.Sources()
	if err != nil {
		return nil, err
	}
	var out []model.Candidate
	if address := sources[path.Base(folder)]; address != "" {
		out, err = s.linked(ctx, address, fresh)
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
			return nil, &folderError{errNoNames}
		}
		return out, nil
	}

	named, err := s.releases(ctx, query, fresh)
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

// completed fills what the link to a release does not tell.
func completed(c model.Candidate, release model.Release) model.Candidate {
	if c.Artist == "" && len(release.Tracks) > 0 {
		c.Artist = wrkit.Get(release.Tracks[0].Tags, model.TagAlbumArtist)
	}
	if c.Tracks == 0 {
		c.Tracks = len(release.Tracks)
	}
	if c.ByFingerprint && len(release.Tracks) > 0 {
		c = described(c, release.Tracks[0].Tags)
	}
	return c
}
