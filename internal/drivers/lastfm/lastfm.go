// Package lastfm asks Last.fm for the genres of an album or artist.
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
)

const (
	address = "https://ws.audioscrobbler.com/2.0/"
	agent   = "Kontor"
	// perSecond is what Last.fm gets at most.
	perSecond = 1
	// timeout ends a request: a preview waits for it.
	timeout = 10 * time.Second
	// maxAnswer is the longest answer read, in bytes.
	maxAnswer = 1 << 20

	methodAlbum  = "album.gettoptags"
	methodArtist = "artist.gettoptags"
)

// The error codes of Last.fm's API.
const (
	codeUnknown      = 6 // no such album or artist
	codeInvalidKey   = 10
	codeSuspendedKey = 26
	codeTooMany      = 29
)

var (
	errKey  = errors.New("API key refused")
	errBusy = errors.New("too many requests")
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
	return &Client{client: client, key: key, limiter: rate.NewLimiter(rate.Limit(perSecond), 1)}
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

// tagList is a list of tags; Last.fm sends a single one without the list.
type tagList []tag

func (l *tagList) UnmarshalJSON(data []byte) error {
	if len(data) == 0 || data[0] != '{' {
		return json.Unmarshal(data, (*[]tag)(l))
	}
	var one tag
	if err := json.Unmarshal(data, &one); err != nil {
		return err
	}
	*l = tagList{one}
	return nil
}

// read takes the tags out of an answer. Errors come as
// {"error":6,"message":"..."}, with whatever status.
func read(data []byte, status int) (tagList, error) {
	var answer struct {
		Error   int    `json:"error"`
		Message string `json:"message"`
		TopTags struct {
			Tag tagList `json:"tag"`
		} `json:"toptags"`
	}
	err := json.Unmarshal(data, &answer)

	switch {
	case answer.Error == codeUnknown:
		return nil, nil
	case answer.Error == codeInvalidKey || answer.Error == codeSuspendedKey:
		return nil, errKey
	case answer.Error == codeTooMany:
		return nil, errBusy
	case answer.Error != 0:
		return nil, fmt.Errorf("error %d: %s", answer.Error, answer.Message)
	case status != http.StatusOK:
		return nil, fmt.Errorf("status %d", status)
	}
	return answer.TopTags.Tag, err
}
