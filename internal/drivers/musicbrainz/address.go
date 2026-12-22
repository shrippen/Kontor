package musicbrainz

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"kontor/internal/model"
)

// ByAddress finds the releases linked to an album's page elsewhere, e.g.
// https://www.deezer.com/album/12 (W-02). MusicBrainz compares addresses
// letter by letter, so the usual spellings are asked for at once. An error
// does not name the address: it may hold a key.
func (c *Client) ByAddress(ctx context.Context, address string) ([]model.Candidate, error) {
	values := url.Values{"resource": spellings(address), "inc": {"release-rels"}, "fmt": {"json"}}
	data, err := c.get(ctx, c.base+"/url?"+values.Encode())
	if errors.Is(err, ErrNotFound) { // only when one spelling was asked for
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("look up an album's page: %w", err)
	}
	return linked(data)
}

// spellings are the ways MusicBrainz may hold an address: as it is, with
// https and without what a link gathers on its way (query, last slash), and
// as MusicBrainz itself writes the services it knows.
func spellings(address string) []string {
	out := []string{address}
	link, err := url.Parse(address)
	if err != nil {
		return out
	}
	link.Scheme, link.Host, link.Fragment = "https", strings.ToLower(link.Host), ""
	out = append(out, link.String())
	link.RawQuery = ""
	bare := strings.TrimSuffix(link.String(), "/")
	out = append(out, bare, bare+"/")
	if tag, value, ok := albumLink(address); ok && pageOf[tag] != "" {
		out = append(out, pageOf[tag]+value)
	}

	slices.Sort(out)
	return slices.Compact(out)
}

// pageOf is how MusicBrainz writes the album page of a service, up to the
// value of its tag.
var pageOf = map[string]string{
	"DISCOGS_ALBUMID":  "https://www.discogs.com/release/",
	"SPOTIFY_ALBUM_ID": "https://open.spotify.com/album/",
	"DEEZER_ALBUM_ID":  "https://www.deezer.com/album/",
	"TIDAL_ALBUM_ID":   "https://tidal.com/album/",
}

// addressed is one address MusicBrainz knows, with its releases.
type addressed struct {
	Relations []struct {
		Release *struct {
			ID      string `json:"id"`
			Title   string `json:"title"`
			Date    string `json:"date"`
			Country string `json:"country"`
		} `json:"release"`
	} `json:"relations"`
}

// linked reads the first releases, each once. For one address MusicBrainz answers
// with it, for several with a list. A link that ended still names the album.
func linked(data []byte) ([]model.Candidate, error) {
	var answer struct {
		addressed
		URLs []addressed `json:"urls"`
	}
	if err := json.Unmarshal(data, &answer); err != nil {
		return nil, fmt.Errorf("read addresses: %w", err)
	}

	var out []model.Candidate
	seen := map[string]bool{}
	for _, a := range append(answer.URLs, answer.addressed) {
		for _, relation := range a.Relations {
			r := relation.Release
			if r == nil || seen[r.ID] {
				continue
			}
			if len(out) == searchLimit {
				return out, nil
			}
			seen[r.ID] = true
			c := model.Candidate{ReleaseID: r.ID, Title: r.Title, Country: r.Country}
			c.Year, _ = strconv.Atoi(r.Date[:min(4, len(r.Date))])
			out = append(out, c)
		}
	}
	return out, nil
}
