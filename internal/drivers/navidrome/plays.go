package navidrome

import (
	"context"
	"net/url"
	"strconv"

	"kontor/internal/model"
)

const (
	// pageAlbums is the most one call of getAlbumList2 gives.
	pageAlbums = 500
	maxPages   = 200
)

// Plays returns how often the user heard each album they ever played, with
// its album artist. An artist comes once per such album.
func (c *Client) Plays(ctx context.Context) ([]model.Played, error) {
	var out []model.Played
	for page := range maxPages {
		// "frequent" lists only what was played, the most first.
		answer, err := c.ask(ctx, "getAlbumList2", url.Values{"type": {"frequent"},
			"size": {strconv.Itoa(pageAlbums)}, "offset": {strconv.Itoa(page * pageAlbums)}})
		if err != nil {
			return nil, err
		}
		for _, album := range answer.AlbumList.Albums {
			out = append(out, model.Played{Artist: album.Artist, Plays: album.PlayCount})
		}
		if len(answer.AlbumList.Albums) < pageAlbums {
			break
		}
	}
	return out, nil
}
