// Package lyrics fetches song lyrics from LRCLIB, with wrtag's client.
package lyrics

import (
	"context"
	"errors"
	"net/http"
	"time"

	"go.senan.xyz/wrtag/lyrics"
	"golang.org/x/time/rate"
)

const (
	// perSecond is what LRCLIB gets at most (REVIEW.md: one a second).
	perSecond = 1
	// timeout ends a request: a preview waits for it.
	timeout = 10 * time.Second
)

// Client asks LRCLIB.
type Client struct {
	source *lyrics.LRCLib
}

// New returns a client. A nil http is a plain one with a timeout.
func New(client *http.Client) *Client {
	if client == nil {
		client = &http.Client{Timeout: timeout}
	}
	limiter := rate.NewLimiter(rate.Limit(perSecond), 1)
	return &Client{source: &lyrics.LRCLib{HTTPClient: client, Limiter: limiter}}
}

// Find returns the lyrics of a song, synced if LRCLIB has them, else
// plain. A song LRCLIB does not know, or one without lyrics, gives "".
func (c *Client) Find(ctx context.Context, artist, title string, length time.Duration) (string, error) {
	text, err := c.source.Search(ctx, artist, title, length)
	if errors.Is(err, lyrics.ErrTrackNotFound) {
		return "", nil
	}
	return text, err
}
