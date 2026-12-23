package musicbrainz

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"kontor/internal/model"
)

const (
	// artistLimit is how many artists a search returns: namesakes are many.
	artistLimit = 10

	// pageSize is the most MusicBrainz gives at once; maxPages ends a
	// discography that does not end.
	pageSize = 100
	maxPages = 30
	// MaxGroups is how many release groups of an artist are read at most.
	MaxGroups = maxPages * pageSize
)

// errName means a search without a name.
var errName = errors.New("a search needs a name")

// Artists finds artists by name or alias, best first.
func (c *Client) Artists(ctx context.Context, name string) ([]model.Artist, error) {
	if strings.TrimSpace(name) == "" {
		return nil, errName
	}

	// No field: MusicBrainz then looks at name, sort name and aliases.
	values := url.Values{"query": {phrase(name)}, "limit": {strconv.Itoa(artistLimit)}, "fmt": {"json"}}
	data, err := c.get(ctx, c.base+"/artist?"+values.Encode())
	if err != nil {
		return nil, fmt.Errorf("search artist %q: %w", name, err)
	}
	return artists(data)
}

func artists(data []byte) ([]model.Artist, error) {
	var answer struct {
		Artists []struct {
			ID      string `json:"id"`
			Name    string `json:"name"`
			Comment string `json:"disambiguation"`
			Country string `json:"country"`
			Score   int    `json:"score"`
		} `json:"artists"`
	}
	if err := json.Unmarshal(data, &answer); err != nil {
		return nil, fmt.Errorf("read artist search: %w", err)
	}

	out := make([]model.Artist, 0, len(answer.Artists))
	for _, a := range answer.Artists {
		out = append(out, model.Artist{ID: a.ID, Name: a.Name, Comment: a.Comment, Country: a.Country, Score: a.Score})
	}
	return out, nil
}

// Name returns the name of an artist.
func (c *Client) Name(ctx context.Context, artistID string) (string, error) {
	if !idFormat.MatchString(artistID) {
		return "", fmt.Errorf("%w: %q", ErrID, artistID)
	}
	data, err := c.get(ctx, c.base+"/artist/"+artistID+"?fmt=json")
	if err != nil {
		return "", fmt.Errorf("artist %s: %w", artistID, err)
	}
	var answer struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(data, &answer); err != nil {
		return "", fmt.Errorf("read artist %s: %w", artistID, err)
	}
	return answer.Name, nil
}

// Discography lists all release groups of an artist, page by page. Of more
// than maxPages the first come with ErrCut.
func (c *Client) Discography(ctx context.Context, artistID string) ([]model.ReleaseGroup, error) {
	if !idFormat.MatchString(artistID) {
		return nil, fmt.Errorf("%w: %q", ErrID, artistID)
	}

	var out []model.ReleaseGroup
	for range maxPages {
		page, total, err := c.releaseGroups(ctx, artistID, len(out))
		if err != nil {
			return nil, fmt.Errorf("discography of %s: %w", artistID, err)
		}
		out = append(out, page...)
		if len(page) == 0 || len(out) >= total {
			return out, nil
		}
	}
	return out, ErrCut
}

// releaseGroups reads one page from offset on; total counts all pages.
func (c *Client) releaseGroups(ctx context.Context, artistID string, offset int) (page []model.ReleaseGroup, total int, err error) {
	values := url.Values{"artist": {artistID}, "limit": {strconv.Itoa(pageSize)}, "offset": {strconv.Itoa(offset)}, "fmt": {"json"}}
	data, err := c.get(ctx, c.base+"/release-group?"+values.Encode())
	if err != nil {
		return nil, 0, err
	}

	var answer struct {
		Total  int `json:"release-group-count"`
		Groups []struct {
			ID        string   `json:"id"`
			Title     string   `json:"title"`
			Type      string   `json:"primary-type"`
			Secondary []string `json:"secondary-types"`
			FirstDate string   `json:"first-release-date"`
			Comment   string   `json:"disambiguation"`
		} `json:"release-groups"`
	}
	if err := json.Unmarshal(data, &answer); err != nil {
		return nil, 0, fmt.Errorf("read release groups: %w", err)
	}

	for _, g := range answer.Groups {
		page = append(page, model.ReleaseGroup{ID: g.ID, Title: g.Title, Type: g.Type, Secondary: g.Secondary, FirstDate: g.FirstDate, Comment: g.Comment})
	}
	return page, answer.Total, nil
}
