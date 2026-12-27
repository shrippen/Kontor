// Package listenbrainz asks ListenBrainz for similar artists. The address is
// one of its "labs": it may change or go.
package listenbrainz

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"time"

	"golang.org/x/time/rate"

	"kontor/internal/model"
)

const (
	address = "https://labs.api.listenbrainz.org/similar-artists/json"
	// algorithm is one the service offers: what was heard in one session over
	// 20 years.
	algorithm = "session_based_days_7500_session_300_contribution_5_threshold_10_limit_100_filter_True_skip_30"

	perSecond = 1
	timeout   = 20 * time.Second
	// maxAnswer is the longest answer read, in bytes.
	maxAnswer = 1 << 20
	// kept is how many of the closest artists count.
	kept = 50
)

// ErrBusy means the service wants fewer requests for now.
var ErrBusy = errors.New("too many requests")

// Client asks ListenBrainz.
type Client struct {
	client  *http.Client
	agent   string
	limiter *rate.Limiter
}

// New returns a client; version goes into the User-Agent. A nil http is a
// plain one with a timeout.
func New(client *http.Client, version string) *Client {
	if client == nil {
		client = &http.Client{Timeout: timeout}
	}
	return &Client{client: client, agent: "kontor/" + version, limiter: rate.NewLimiter(perSecond, 1)}
}

// Similar returns the artists closest to the one with this MusicBrainz ID,
// the closest first; none is no error.
func (c *Client) Similar(ctx context.Context, artist model.Artist) ([]model.Artist, error) {
	data, err := c.get(ctx, address+"?"+url.Values{"artist_mbids": {artist.ID}, "algorithm": {algorithm}}.Encode())
	if err != nil {
		return nil, fmt.Errorf("listenbrainz: %w", err)
	}
	out, err := read(data, artist.ID)
	if err != nil {
		return nil, fmt.Errorf("listenbrainz: %w", err)
	}
	return out, nil
}

func (c *Client) get(ctx context.Context, at string) ([]byte, error) {
	if err := c.limiter.Wait(ctx); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, at, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", c.agent)
	res, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	switch {
	case res.StatusCode == http.StatusTooManyRequests:
		return nil, ErrBusy
	case res.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("status %d", res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxAnswer+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxAnswer {
		return nil, fmt.Errorf("answer over %d bytes", maxAnswer)
	}
	return data, nil
}

// similar is one line of the answer.
type similar struct {
	ID    string  `json:"artist_mbid"`
	Name  string  `json:"name"`
	Score float64 `json:"score"`
}

// read takes the artists out of the list, by their score.
func read(data []byte, self string) ([]model.Artist, error) {
	var found []similar
	if err := json.Unmarshal(data, &found); err != nil {
		return nil, fmt.Errorf("read the answer: %w", err)
	}

	slices.SortStableFunc(found, func(a, b similar) int { return cmp.Compare(b.Score, a.Score) })
	var out []model.Artist
	for _, f := range found {
		if f.ID != "" && f.Name != "" && f.ID != self && len(out) < kept {
			out = append(out, model.Artist{ID: f.ID, Name: f.Name})
		}
	}
	return out, nil
}
