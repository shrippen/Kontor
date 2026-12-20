// Package musicbrainz speaks the MusicBrainz web service. wrkit reads the
// answers; the requests are Kontor's own, because wrtag's client neither
// retries nor gives more than one search result.
package musicbrainz

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"golang.org/x/time/rate"

	"kontor/internal/model"
	"kontor/internal/wrkit"
)

const (
	// DefaultURL is the public service. It allows one request per second.
	DefaultURL = "https://musicbrainz.org/ws/2/"
	interval   = time.Second

	attempts  = 5
	timeout   = 30 * time.Second
	releaseIn = "recordings artist-credits labels release-groups genres aliases recording-level-rels artist-rels isrcs work-level-rels work-rels"
)

var (
	ErrID       = errors.New("not a MusicBrainz ID")
	ErrNotFound = errors.New("MusicBrainz does not know this release")
	errBusy     = errors.New("MusicBrainz is busy")
)

var idFormat = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)

// Client asks one MusicBrainz server.
type Client struct {
	base    string
	agent   string
	http    *http.Client
	limiter *rate.Limiter
	pause   time.Duration
}

// New returns a client; version goes into the User-Agent.
func New(base, version string) *Client {
	return &Client{
		base:    strings.TrimSuffix(base, "/"),
		agent:   "kontor/" + version,
		http:    &http.Client{Timeout: timeout},
		limiter: rate.NewLimiter(rate.Every(interval), 1),
		pause:   2 * interval,
	}
}

// Release fetches one release as a proposal for tags.
func (c *Client) Release(ctx context.Context, id string) (model.Release, error) {
	id = strings.ToLower(id)
	if !idFormat.MatchString(id) {
		return model.Release{}, fmt.Errorf("%w: %q", ErrID, id)
	}

	query := url.Values{"fmt": {"json"}, "inc": {releaseIn}}
	data, err := c.get(ctx, c.base+"/release/"+id+"?"+query.Encode())
	if err != nil {
		return model.Release{}, fmt.Errorf("release %s: %w", id, err)
	}
	return wrkit.ParseRelease(data)
}

// get tries again while the service is busy; it often is for a moment.
func (c *Client) get(ctx context.Context, address string) ([]byte, error) {
	var data []byte
	var err error
	for attempt := range attempts {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Duration(attempt) * c.pause):
			}
		}
		if data, err = c.once(ctx, address); !errors.Is(err, errBusy) {
			return data, err
		}
	}
	return nil, err
}

func (c *Client) once(ctx context.Context, address string) ([]byte, error) {
	if err := c.limiter.Wait(ctx); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", c.agent)

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	switch {
	case resp.StatusCode == http.StatusOK:
		return io.ReadAll(resp.Body)
	case resp.StatusCode == http.StatusNotFound:
		return nil, ErrNotFound
	case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= http.StatusInternalServerError:
		return nil, fmt.Errorf("%w (status %d)", errBusy, resp.StatusCode)
	default:
		return nil, fmt.Errorf("MusicBrainz answered %d", resp.StatusCode)
	}
}
