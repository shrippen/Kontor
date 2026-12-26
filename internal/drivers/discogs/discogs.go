// Package discogs asks Discogs for a release (H-04),
// https://www.discogs.com/developers.
package discogs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"time"

	"golang.org/x/time/rate"

	"kontor/internal/model"
)

const (
	api  = "https://api.discogs.com/releases/"
	page = "https://www.discogs.com/release/"
	// agent names the program, as Discogs asks for.
	agent = "Kontor/1.0"
	// perSecond is what Discogs gives an account: 60 a minute.
	perSecond = 1
	timeout   = 20 * time.Second
	// maxAnswer is the longest answer read, in bytes.
	maxAnswer = 4 << 20
)

var (
	// ErrAddress means the address is not that of a release.
	ErrAddress = model.BadInput("not the address of a release at Discogs")

	errToken   = errors.New("token refused")
	errUnknown = errors.New("no such release")
	errBusy    = errors.New("too many requests")
)

// Client asks Discogs.
type Client struct {
	client  *http.Client
	token   string // secret: never part of an error
	limiter *rate.Limiter
}

// New returns a client with the owner's token. A nil http is a plain one
// with a timeout.
func New(client *http.Client, token string) *Client {
	if client == nil {
		client = &http.Client{Timeout: timeout}
	}
	return &Client{client: client, token: token, limiter: rate.NewLimiter(rate.Limit(perSecond), 1)}
}

// path is that of a release: /release/12-Ann-Fog, /de/release/12 or
// the older /Ann-Fog/release/12.
var path = regexp.MustCompile(`^/(?:[^/]+/)?release/(\d{1,12})(?:-[^/]*)?/?$`)

// ID reads the number of a release from the address of its page.
func ID(address string) (int64, error) {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Hostname() != "discogs.com" && u.Hostname() != "www.discogs.com" {
		return 0, ErrAddress
	}
	found := path.FindStringSubmatch(u.Path)
	if found == nil {
		return 0, ErrAddress
	}
	return strconv.ParseInt(found[1], 10, 64)
}

// Release returns what Discogs says of a release, and its address.
func (c *Client) Release(ctx context.Context, id int64) (model.Draft, string, error) {
	number := strconv.FormatInt(id, 10)
	data, err := c.get(ctx, api+number)
	if err != nil {
		return model.Draft{}, "", fmt.Errorf("discogs release %s: %w", number, err)
	}
	draft, err := read(data)
	if err != nil {
		return model.Draft{}, "", fmt.Errorf("discogs release %s: %w", number, err)
	}
	return draft, page + number, nil
}

func (c *Client) get(ctx context.Context, address string) ([]byte, error) {
	if err := c.limiter.Wait(ctx); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", agent)
	req.Header.Set("Authorization", "Discogs token="+c.token)
	res, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden:
		return nil, errToken
	case http.StatusNotFound:
		return nil, errUnknown
	case http.StatusTooManyRequests:
		return nil, errBusy
	default:
		return nil, fmt.Errorf("status %d", res.StatusCode)
	}
	return io.ReadAll(io.LimitReader(res.Body, maxAnswer))
}

func read(data []byte) (model.Draft, error) {
	var r release
	if err := json.Unmarshal(data, &r); err != nil {
		return model.Draft{}, err
	}
	return r.draft(), nil
}
