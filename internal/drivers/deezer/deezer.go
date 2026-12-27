// Package deezer asks Deezer for similar artists. Deezer knows no MusicBrainz
// ID: an artist is found by a name only one of them has.
//
//	name ─► /search/artist ─► one of that name ─► /artist/<id>/related
package deezer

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
	"strconv"
	"time"

	"golang.org/x/time/rate"

	"kontor/internal/model"
	"kontor/internal/wrkit"
)

const (
	address = "https://api.deezer.com/"
	// perSecond is what a service gets at most (REVIEW.md).
	perSecond = 1
	timeout   = 15 * time.Second
	// maxAnswer is the longest answer read, in bytes.
	maxAnswer = 1 << 20

	searched = 25 // namesakes looked at
	kept     = 50 // related artists that count
	// clearLead is how many times the fans of any namesake the one meant has.
	clearLead = 100

	codeQuota = 4 // too many requests
)

// ErrBusy means Deezer wants fewer requests for now.
var ErrBusy = errors.New("too many requests")

var errNoData = errors.New("an answer without data")

// Client asks Deezer.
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

// Pace has the requests wait at a limit shared with whoever else asks Deezer.
func (c *Client) Pace(shared *rate.Limiter) { c.limiter = shared }

type found struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Fans int    `json:"nb_fan"`
}

// Similar returns the artists related to the one of this name, the closest
// first. A name no artist of Deezer has, or several alike, gives none.
func (c *Client) Similar(ctx context.Context, artist model.Artist) ([]model.Artist, error) {
	id, err := c.find(ctx, artist.Name)
	if err != nil || id == 0 {
		return nil, err
	}
	related, err := c.list(ctx, "artist/"+strconv.FormatInt(id, 10)+"/related", url.Values{"limit": {strconv.Itoa(kept)}})
	if err != nil {
		return nil, fmt.Errorf("deezer related: %w", err)
	}

	var out []model.Artist
	for _, a := range related {
		if a.Name != "" && len(out) < kept {
			out = append(out, model.Artist{Name: a.Name})
		}
	}
	return out, nil
}

// find is the artist of exactly this name, 0 for none. Of namesakes it is the
// one with by far the most fans: Deezer lists known artists several times,
// empty or with a handful. Without such a lead nobody can tell, and it is 0.
func (c *Client) find(ctx context.Context, name string) (int64, error) {
	hits, err := c.list(ctx, "search/artist", url.Values{"q": {name}, "limit": {strconv.Itoa(searched)}})
	if err != nil {
		return 0, fmt.Errorf("deezer search: %w", err)
	}

	want := wrkit.TitleKey(name)
	namesakes := slices.DeleteFunc(hits, func(hit found) bool { return wrkit.TitleKey(hit.Name) != want })
	slices.SortStableFunc(namesakes, func(a, b found) int { return cmp.Compare(b.Fans, a.Fans) })
	switch {
	case len(namesakes) == 0:
		return 0, nil
	case len(namesakes) > 1 && namesakes[0].Fans < clearLead*max(namesakes[1].Fans, 1):
		return 0, nil
	}
	return namesakes[0].ID, nil
}

// list reads {"data": [...]}. Errors come with status 200, as
// {"error": {"code": 4}}.
func (c *Client) list(ctx context.Context, path string, query url.Values) ([]found, error) {
	if err := c.limiter.Wait(ctx); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address+path+"?"+query.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", c.agent)
	res, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", res.StatusCode)
	}

	var answer struct {
		Data  []found `json:"data"`
		Error *struct {
			Code int `json:"code"`
		} `json:"error"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, maxAnswer)).Decode(&answer); err != nil {
		return nil, fmt.Errorf("read the answer: %w", err)
	}
	switch {
	case answer.Error != nil && answer.Error.Code == codeQuota:
		return nil, ErrBusy
	case answer.Error != nil:
		return nil, fmt.Errorf("error %d", answer.Error.Code)
	case answer.Data == nil:
		return nil, errNoData
	}
	return answer.Data, nil
}
