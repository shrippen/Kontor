// Package lastfm asks Last.fm for the genres of an album or artist, and for
// similar artists.
package lastfm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"golang.org/x/time/rate"

	"kontor/internal/model"
)

const (
	address = "https://ws.audioscrobbler.com/2.0/"
	agent   = "Kontor"
	// perSecond is what Last.fm gets at most.
	perSecond = 1
	// timeout ends a request: a preview waits for it.
	timeout = 10 * time.Second
	// maxRedirects is where a chain of redirects ends.
	maxRedirects = 3
	// maxAnswer is the longest answer read, in bytes.
	maxAnswer = 1 << 20

	methodAlbum  = "album.gettoptags"
	methodArtist = "artist.gettoptags"
)

// The error codes of Last.fm's API.
const (
	codeAuthFailed   = 4
	codeUnknown      = 6 // no such album or artist
	codeInvalidKey   = 10
	codeSuspendedKey = 26
	codeTooMany      = 29
	codeNoAccess     = 33 // the account may no longer use the key
)

var (
	errBusy     = errors.New("too many requests")
	errRedirect = errors.New("redirect refused")
)

// Client asks Last.fm.
type Client struct {
	client  *http.Client
	key     string // secret: never part of an error
	limiter *rate.Limiter
}

// New returns a client with the API key. A nil http is a plain one with a
// timeout.
func New(client *http.Client, key string) *Client {
	if client == nil {
		client = &http.Client{Timeout: timeout}
	}
	own := *client
	own.CheckRedirect = checkRedirect
	return &Client{client: &own, key: key, limiter: rate.NewLimiter(rate.Limit(perSecond), 1)}
}

// checkRedirect follows only on the same host and never down to http: the
// Referer of a redirect holds the address, and that the key.
func checkRedirect(next *http.Request, via []*http.Request) error {
	first := via[0]
	downgrade := first.URL.Scheme == "https" && next.URL.Scheme != "https"
	if next.URL.Host != first.URL.Host || downgrade || len(via) >= maxRedirects {
		return errRedirect
	}
	return nil
}

// Album returns the genres of an album, the heaviest first. An album Last.fm
// does not know has none.
func (c *Client) Album(ctx context.Context, artist, album string) ([]string, error) {
	return c.topTags(ctx, methodAlbum, url.Values{"artist": {artist}, "album": {album}})
}

// Artist is Album for an artist.
func (c *Client) Artist(ctx context.Context, artist string) ([]string, error) {
	return c.topTags(ctx, methodArtist, url.Values{"artist": {artist}})
}

// topTags is the genres among the tags of what the query names.
func (c *Client) topTags(ctx context.Context, method string, query url.Values) ([]string, error) {
	data, status, err := c.get(ctx, method, query)
	if err != nil {
		return nil, fmt.Errorf("last.fm %s: %w", method, err)
	}
	tags, err := read(data, status)
	if err != nil {
		return nil, fmt.Errorf("last.fm %s: %w", method, err)
	}
	return genresOf(tags), nil
}

// get sends one request. No error names the address: it holds the key.
func (c *Client) get(ctx context.Context, method string, query url.Values) ([]byte, int, error) {
	if err := c.limiter.Wait(ctx); err != nil {
		return nil, 0, err
	}
	query.Set("method", method)
	query.Set("autocorrect", "1")
	query.Set("format", "json")
	query.Set("api_key", c.key)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address+"?"+query.Encode(), nil)
	if err != nil {
		return nil, 0, withoutAddress(err)
	}
	req.Header.Set("User-Agent", agent)

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, 0, withoutAddress(err)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer+1))
	if err != nil {
		return nil, 0, withoutAddress(err)
	}
	if len(data) > maxAnswer {
		return nil, 0, fmt.Errorf("answer over %d bytes", maxAnswer)
	}
	return data, resp.StatusCode, nil
}

// withoutAddress keeps the cause of net/http's error and drops the address
// it quotes, e.g. `Get "https://…&api_key=…": EOF` becomes `EOF`.
func withoutAddress(err error) error {
	var quoting *url.Error
	if errors.As(err, &quoting) {
		return quoting.Err
	}
	return err
}

// tag is one of the words listeners gave, with its weight from 0 to 100.
type tag struct {
	Name  string `json:"name"`
	Count weight `json:"count"`
}

// weight is a count that comes as a number or as text.
type weight int

func (w *weight) UnmarshalJSON(data []byte) error {
	var n json.Number
	if err := json.Unmarshal(data, &n); err != nil {
		return err
	}
	i, err := n.Int64()
	*w = weight(i)
	return err
}

// list is a list of an answer; Last.fm sends a single one without the list.
type list[T any] []T

func (l *list[T]) UnmarshalJSON(data []byte) error {
	if len(data) == 0 || data[0] != '{' {
		return json.Unmarshal(data, (*[]T)(l))
	}
	var one T
	if err := json.Unmarshal(data, &one); err != nil {
		return err
	}
	*l = list[T]{one}
	return nil
}

type tagList = list[tag]

// read takes the tags out of an answer.
func read(data []byte, status int) (tagList, error) {
	var answer struct {
		TopTags struct {
			Tag tagList `json:"tag"`
		} `json:"toptags"`
	}
	known, err := parse(data, status, &answer)
	if !known {
		return nil, err
	}
	return answer.TopTags.Tag, err
}

// parse reads an answer into into; known is false for what Last.fm does not
// know. Errors come as {"error":6,"message":"..."}, with whatever status. The
// message is left out: it could repeat the key.
func parse(data []byte, status int, into any) (known bool, err error) {
	var failed struct {
		Error int `json:"error"`
	}
	bad := json.Unmarshal(data, &failed)

	switch {
	case failed.Error == codeUnknown:
		return false, nil
	case refusesKey(failed.Error, status):
		return false, model.ErrKeyRefused
	case failed.Error == codeTooMany:
		return false, errBusy
	case failed.Error != 0:
		return false, fmt.Errorf("error %d", failed.Error)
	case status != http.StatusOK:
		return false, fmt.Errorf("status %d", status)
	case bad != nil:
		return false, bad
	}
	return true, json.Unmarshal(data, into)
}

// refusesKey: by the code, or by the status alone where there is none.
func refusesKey(code, status int) bool {
	switch code {
	case codeAuthFailed, codeInvalidKey, codeSuspendedKey, codeNoAccess:
		return true
	}
	return code == 0 && (status == http.StatusUnauthorized || status == http.StatusForbidden)
}
