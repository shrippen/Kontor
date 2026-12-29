// Package musicbrainz speaks the MusicBrainz web service. The requests are
// Kontor's own; wrkit reads the answers.
package musicbrainz

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/time/rate"

	"kontor/internal/drivers/outside"
	"kontor/internal/model"
	"kontor/internal/wrkit"
)

const (
	// interval is one request's share of time unless PerSecond says else: the
	// public service allows one per second.
	interval = time.Second

	attempts = 5
	// longestWait caps a Retry-After, so a wrong one cannot stop Kontor.
	longestWait = time.Minute
	timeout     = 30 * time.Second
	// maxAnswer is far above the largest release, in bytes.
	maxAnswer = 64 << 20
	releaseIn = "recordings artist-credits labels release-groups genres aliases recording-level-rels artist-rels isrcs work-level-rels work-rels url-rels"
)

var (
	ErrID = errors.New("not a MusicBrainz ID")
	// ErrCut means an artist has more releases than Kontor asks for.
	ErrCut      = errors.New("the artist has more releases than Kontor reads; the rest is missing")
	ErrNotFound = errors.New("MusicBrainz does not know this release")
	// ErrRefused means MusicBrainz will not answer this request, now or later.
	ErrRefused = errors.New("MusicBrainz refuses the request")
	// ErrBusy means MusicBrainz is busy, broken or not reachable: the same
	// request may work later.
	ErrBusy = errors.New("MusicBrainz is busy")
)

var idFormat = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)

// Client asks one MusicBrainz server.
type Client struct {
	base    string
	service *outside.Client
	limiter *rate.Limiter // the pace of service
	pause   time.Duration
}

// New returns a client; version goes into the User-Agent.
func New(base, version string) *Client {
	rules := outside.Rules{Agent: "kontor/" + version, PerSecond: rate.Every(interval), Timeout: timeout, Most: maxAnswer}
	c := &Client{
		base:    strings.TrimSuffix(base, "/"),
		service: outside.New(nil, rules),
		limiter: rate.NewLimiter(rules.PerSecond, 1),
		pause:   2 * interval,
	}
	c.service.Pace(c.limiter)
	return c
}

// PerSecond sets how many requests may go out each second, for a mirror;
// settings refuses more than one for the public service.
func (c *Client) PerSecond(requests int) {
	c.limiter.SetLimit(rate.Limit(requests))
}

// ValidID says whether text has the form of a MusicBrainz ID.
func ValidID(text string) bool { return idFormat.MatchString(text) }

// Release fetches one release as a proposal for tags. id may also be a
// release's address (".../release/<id>[/...]"); its host is not used.
func (c *Client) Release(ctx context.Context, id string) (model.Release, error) {
	id, ok := ReleaseID(id)
	if !ok {
		return model.Release{}, fmt.Errorf("%w: %q", ErrID, id)
	}

	query := url.Values{"fmt": {"json"}, "inc": {releaseIn}}
	data, err := c.get(ctx, c.base+"/release/"+id+"?"+query.Encode())
	if err != nil {
		return model.Release{}, fmt.Errorf("release %s: %w", id, err)
	}
	return parse(data)
}

// parse is wrkit's proposal plus the IDs of other services (E-19), the
// same on every track.
func parse(data []byte) (model.Release, error) {
	release, err := wrkit.ParseRelease(data)
	if err != nil {
		return model.Release{}, err
	}
	links, err := linkTags(data)
	if err != nil {
		return model.Release{}, err
	}
	for _, track := range release.Tracks {
		maps.Copy(track.Tags, links)
	}
	return release, nil
}

// ReleaseID takes the ID out of a release's address, or takes the text as
// an ID; ok says whether the result looks like an ID.
func ReleaseID(text string) (id string, ok bool) {
	id = releaseID(text)
	return id, idFormat.MatchString(id)
}

// releaseID takes the ID out of an address such as
// https://musicbrainz.org/release/<id>/cover-art or ...?tab=details.
// Anything else is taken as an ID.
func releaseID(text string) string {
	text = strings.ToLower(strings.TrimSpace(text))
	address, err := url.Parse(text)
	if err != nil || address.Host == "" {
		return text
	}
	kind, rest, _ := strings.Cut(strings.Trim(address.Path, "/"), "/")
	if kind != "release" {
		return text
	}
	id, _, _ := strings.Cut(rest, "/") // e.g. <id>/cover-art
	return id
}

// busyError is a busy service or a dropped connection, with the wait the
// service asked for (Retry-After), if any.
type busyError struct {
	err   error
	after time.Duration
}

func (e *busyError) Error() string                      { return e.err.Error() }
func (e *busyError) Unwrap() error                      { return e.err }
func (e *busyError) Is(target error) bool               { return target == ErrBusy }
func (e *busyError) wait(d time.Duration) time.Duration { return max(d, e.after) }

// get tries again while the service is busy or the network gone; both often
// are for a moment. The wait grows with each try, and is at least what
// the service asked for.
func (c *Client) get(ctx context.Context, address string) ([]byte, error) {
	var data []byte
	var err error
	var busy *busyError
	for attempt := range attempts {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(busy.wait(time.Duration(attempt) * c.pause)):
			}
		}
		if data, err = c.once(ctx, address); !errors.As(err, &busy) {
			return data, err
		}
	}
	return nil, err
}

func (c *Client) once(ctx context.Context, address string) ([]byte, error) {
	data, status, header, err := c.service.Fetch(ctx, address)
	// A redirect the service does not take, e.g. to another host, has a
	// status: that is the answer, and refused.
	if err != nil && (status == 0 || ctx.Err() != nil) {
		return nil, dropped(ctx, err)
	}

	switch {
	case status == http.StatusOK:
		return data, nil
	case status == http.StatusNotFound:
		return nil, ErrNotFound
	case status == http.StatusTooManyRequests || status >= http.StatusInternalServerError:
		return nil, &busyError{err: fmt.Errorf("%w (status %d)", ErrBusy, status), after: retryAfter(header)}
	default:
		return nil, fmt.Errorf("%w (status %d)", ErrRefused, status)
	}
}

// retryAfter reads Retry-After in seconds; 0 when absent or not seconds.
func retryAfter(header http.Header) time.Duration {
	seconds, err := strconv.Atoi(header.Get("Retry-After"))
	if err != nil || seconds < 0 {
		return 0
	}
	return min(time.Duration(seconds)*time.Second, longestWait)
}

// dropped makes a network failure busy, so it is tried again; what waiting
// cannot change (a wrong address, a bad certificate) and a cancel are not.
func dropped(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return err
	}
	var opErr *net.OpError
	var dnsErr *net.DNSError
	var netErr net.Error // *url.Error is one too, so only its Timeout counts
	var badCert *tls.CertificateVerificationError
	switch {
	case errors.As(err, &badCert):
		return err
	case errors.As(err, &opErr), errors.As(err, &dnsErr), errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF),
		errors.As(err, &netErr) && netErr.Timeout():
		return &busyError{err: err}
	}
	return err
}
