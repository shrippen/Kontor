// Package coverart loads covers: of books (G-03) from Amazon's picture hosts,
// whose addresses Audible and Audnexus name; of albums (C-01, C-03) from the
// Cover Art Archive, by the ID of a release of MusicBrainz, and from Deezer,
// by the ISRC of a track.
//
//	Amazon ───────────────────► m.media-amazon.com ...
//	Front ─► coverartarchive.org ─307─► archive.org ─302─► ia….archive.org
//	Deezer ─► api.deezer.com ─► cdn-images.dzcdn.net
//
// An address comes out of an answer, so every host is checked, redirects too:
// any other could be one of the owner's own network.
package coverart

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png" // both have it
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"golang.org/x/time/rate"

	"kontor/internal/drivers/outside"
)

const (
	maxPicture = 10 << 20 // bytes
	maxSide    = 5000     // pixels
	redirects  = 3
	perSecond  = 1
	// timeout is for a picture with its redirects and the waits between them;
	// at the archive for release and group together.
	timeout = 30 * time.Second

	// amazonAgent names neither the user nor the program.
	amazonAgent = "audiobook-search/1.0"

	// The Cover Art Archive, its front picture of 1200 pixels, and the host
	// it keeps the files on.
	archive    = "https://coverartarchive.org/"
	front      = "/front-1200"
	archiveAPI = "coverartarchive.org"
	archiveOrg = "archive.org"
)

// pictureHosts are Amazon's hosts for pictures.
var pictureHosts = []string{
	"m.media-amazon.com",
	"images-na.ssl-images-amazon.com", "images-eu.ssl-images-amazon.com", "images-fe.ssl-images-amazon.com",
}

var (
	// ErrPicture means an address leads elsewhere than to a picture of the
	// source, or to one that is no cover: too big, or neither JPEG nor PNG.
	ErrPicture = errors.New("no picture that can be a cover")
	// ErrBusy means the source wants fewer requests for now.
	ErrBusy = errors.New("too many requests")

	errAbsent = errors.New("no picture there")
)

// plain says what becomes of a redirect to http.
type plain int

const (
	plainRefused plain = iota
	plainRaised        // asked by https instead: the archive redirects so
)

// source is one place pictures come from.
type source struct {
	agent   string
	has     func(host string) bool
	plain   plain
	limiter *rate.Limiter
}

// Client loads covers.
type Client struct {
	client                *http.Client
	amazon, archive       source
	deezerAPI, deezerPics source
	deadline              time.Duration // of Front
}

// New returns a client; version goes into the User-Agent the archive sees, as
// MusicBrainz sees it. A nil http is a plain one with a timeout.
func New(client *http.Client, version string) *Client {
	if client == nil {
		client = &http.Client{Timeout: timeout}
	}
	limit := func() *rate.Limiter { return rate.NewLimiter(rate.Limit(perSecond), 1) }
	return &Client{
		client:   client,
		deadline: timeout,
		amazon:   source{agent: amazonAgent, limiter: limit(), has: func(host string) bool { return slices.Contains(pictureHosts, host) }},
		archive: source{agent: "kontor/" + version, limiter: limit(), plain: plainRaised, has: func(host string) bool {
			return host == archiveAPI || host == archiveOrg || strings.HasSuffix(host, "."+archiveOrg)
		}},
		deezerAPI:  source{agent: "kontor/" + version, limiter: limit(), has: func(host string) bool { return host == deezerHost }},
		deezerPics: source{agent: "kontor/" + version, limiter: limit(), has: func(host string) bool { return slices.Contains(deezerPictureHosts, host) }},
	}
}

// Amazon loads the picture at an address Audible or Audnexus names.
func (c *Client) Amazon(ctx context.Context, address string) ([]byte, error) {
	data, err := c.picture(ctx, c.amazon, address)
	if err != nil {
		return nil, fmt.Errorf("amazon cover %q: %w", address, err)
	}
	return data, nil
}

// Front loads the front cover of a release, else that of its release group,
// which may be of another edition; group may be "". nil without an error
// means the archive has none.
func (c *Client) Front(ctx context.Context, release, group string) ([]byte, error) {
	// One deadline for both, else a slow archive holds the answer twice as long.
	ctx, cancel := context.WithTimeout(ctx, c.deadline)
	defer cancel()

	data, err := c.picture(ctx, c.archive, archive+"release/"+url.PathEscape(release)+front)
	if errors.Is(err, errAbsent) && group != "" {
		data, err = c.picture(ctx, c.archive, archive+"release-group/"+url.PathEscape(group)+front)
	}
	if errors.Is(err, errAbsent) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("cover of release %s: %w", release, err)
	}
	return data, nil
}

func (c *Client) picture(ctx context.Context, from source, address string) ([]byte, error) {
	at, err := url.Parse(address)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrPicture, err)
	}
	res, err := c.get(ctx, from, at)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if err := refused(res.StatusCode); err != nil {
		return nil, err
	}
	return read(res.Body)
}

// get asks for an address and follows its redirects as far as they are
// allowed.
func (c *Client) get(ctx context.Context, from source, at *url.URL) (*http.Response, error) {
	if err := from.allows(at); err != nil {
		return nil, err
	}
	if err := from.limiter.Wait(ctx); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, at.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", from.agent)

	client := *c.client
	client.CheckRedirect = func(next *http.Request, before []*http.Request) error {
		if len(before) > redirects {
			return fmt.Errorf("%w: too many redirects", ErrPicture)
		}
		if from.plain == plainRaised && next.URL.Scheme == "http" {
			next.URL.Scheme = "https"
		}
		if err := from.allows(next.URL); err != nil {
			return err
		}
		return from.limiter.Wait(ctx) // a request like any other
	}
	return client.Do(req)
}

func (s source) allows(at *url.URL) error {
	// Host has the port, if one is named: none is.
	if at.Scheme != "https" || at.User != nil || !s.has(at.Host) {
		return fmt.Errorf("%w: from %s://%s", ErrPicture, at.Scheme, at.Host)
	}
	return nil
}

// refused says why there is no picture to read, or nil.
func refused(status int) error {
	switch status {
	case http.StatusOK:
		return nil
	case http.StatusNotFound:
		return errAbsent
	case http.StatusTooManyRequests, http.StatusServiceUnavailable:
		return ErrBusy
	}
	return fmt.Errorf("status %d", status)
}

// read takes in a picture, if it can be a cover.
func read(body io.Reader) ([]byte, error) {
	data, err := outside.Read(body, maxPicture)
	if errors.Is(err, outside.ErrTooLong) {
		return nil, fmt.Errorf("%w: %w", ErrPicture, err)
	}
	if err != nil {
		return nil, err
	}
	// The head tells the size before anybody decodes the rest.
	size, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrPicture, err)
	}
	if format != "jpeg" && format != "png" {
		return nil, fmt.Errorf("%w: %s", ErrPicture, format)
	}
	if min(size.Width, size.Height) < 1 || max(size.Width, size.Height) > maxSide {
		return nil, fmt.Errorf("%w: %d × %d pixels", ErrPicture, size.Width, size.Height)
	}
	return data, nil
}
