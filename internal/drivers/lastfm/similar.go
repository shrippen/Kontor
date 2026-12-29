package lastfm

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"

	"kontor/internal/model"
)

const (
	methodSimilar = "artist.getsimilar"
	// keptSimilar is how many of the closest artists count.
	keptSimilar = 50
)

var errNoList = errors.New("an answer without the list")

// Similar returns the artists closest to the one with this name, the closest
// first; an artist Last.fm does not know has none.
func (c *Client) Similar(ctx context.Context, artist model.Artist) ([]model.Artist, error) {
	out, err := c.similar(ctx, artist.Name)
	if err != nil {
		c.note(err)
		return nil, fmt.Errorf("last.fm %s: %w", methodSimilar, err)
	}
	return out, nil
}

func (c *Client) similar(ctx context.Context, name string) ([]model.Artist, error) {
	data, status, err := c.get(ctx, methodSimilar, url.Values{"artist": {name}, "limit": {strconv.Itoa(keptSimilar)}})
	if err != nil {
		return nil, err
	}
	var answer struct {
		Similar *struct {
			Artist list[struct {
				Name string `json:"name"`
				ID   string `json:"mbid"`
			}] `json:"artist"`
		} `json:"similarartists"`
	}
	known, err := parse(data, status, &answer)
	if !known || err != nil {
		return nil, err
	}
	if answer.Similar == nil {
		return nil, errNoList
	}

	var out []model.Artist
	for _, a := range answer.Similar.Artist {
		if a.Name != "" && len(out) < keptSimilar {
			out = append(out, model.Artist{ID: a.ID, Name: a.Name})
		}
	}
	return out, nil
}
