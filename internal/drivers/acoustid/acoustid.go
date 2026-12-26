// Package acoustid asks AcoustID which releases a fingerprint is known from.
package acoustid

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/time/rate"

	"kontor/internal/model"
)

const (
	address = "https://api.acoustid.org/v2/lookup"
	agent   = "Kontor"
	// perSecond is what every service gets at most (REVIEW.md).
	perSecond = 1
	// timeout ends a request: a search waits for it.
	timeout = 10 * time.Second
	// maxAnswer is the longest answer read, in bytes: a popular song is on
	// hundreds of releases.
	maxAnswer = 4 << 20
	// minScore is how alike two sounds must be to count, 1 at most.
	minScore = 0.8

	statusOK = "ok"
)

// Numbers of AcoustID's errors.
const (
	codeFingerprint = 3 // the fingerprint is none
	codeKey         = 4
	codeUserKey     = 6
	codeLength      = 8 // the length is none
	codeNoUserKey   = 21
)

// Client asks AcoustID.
type Client struct {
	client  *http.Client
	key     string // secret, as is user: never part of an error
	user    string
	limiter *rate.Limiter
}

// New returns a client with the API key of the application and that of the
// user, which lookups need from 2027 on. A nil http is a plain one with a
// timeout.
func New(client *http.Client, key, user string) *Client {
	if client == nil {
		client = &http.Client{Timeout: timeout}
	}
	return &Client{client: client, key: key, user: user, limiter: rate.NewLimiter(rate.Limit(perSecond), 1)}
}

// Lookup returns what AcoustID knows of a sound of this length; nothing for
// one it does not know well enough.
func (c *Client) Lookup(ctx context.Context, fingerprint string, length time.Duration) (model.Heard, error) {
	data, status, err := c.post(ctx, url.Values{
		"client":      {c.key},
		"user":        {c.user},
		"duration":    {strconv.Itoa(int(math.Round(length.Seconds())))},
		"fingerprint": {fingerprint},
		"meta":        {"recordings releases"},
	})
	if err != nil {
		return model.Heard{}, fmt.Errorf("acoustid: %w", err)
	}
	heard, err := read(data, status)
	if err != nil {
		return model.Heard{}, fmt.Errorf("acoustid: %w", err)
	}
	return heard, nil
}

// post sends one request, the keys in its body: an address ends up in logs.
func (c *Client) post(ctx context.Context, form url.Values) ([]byte, int, error) {
	if err := c.limiter.Wait(ctx); err != nil {
		return nil, 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, address, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, 0, withoutAddress(err)
	}
	req.Header.Set("User-Agent", agent)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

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
// it quotes.
func withoutAddress(err error) error {
	var quoting *url.Error
	if errors.As(err, &quoting) {
		return quoting.Err
	}
	return err
}

// answer is what Kontor reads of a lookup.
type answer struct {
	Status string `json:"status"`
	Error  struct {
		Code int `json:"code"`
	} `json:"error"`
	Results []struct {
		Score      float64 `json:"score"`
		Recordings []struct {
			ID       string `json:"id"`
			Releases []struct {
				ID string `json:"id"`
			} `json:"releases"`
		} `json:"recordings"`
	} `json:"results"`
}

// read takes an answer apart. Errors come as
// {"status":"error","error":{"code":4,"message":"..."}}; the message is left
// out: it could repeat the key.
func read(data []byte, status int) (model.Heard, error) {
	var got answer
	err := json.Unmarshal(data, &got)

	switch code := got.Error.Code; {
	case code == codeKey, code == codeUserKey, code == codeNoUserKey:
		return model.Heard{}, fmt.Errorf("%w: error %d", model.ErrKeyRefused, code)
	case code == codeFingerprint, code == codeLength: // about this file, now and later
		return model.Heard{}, nil
	case code != 0:
		return model.Heard{}, fmt.Errorf("error %d", code)
	case status != http.StatusOK:
		return model.Heard{}, fmt.Errorf("status %d", status)
	case err != nil:
		return model.Heard{}, errors.New("unreadable answer")
	case got.Status != statusOK:
		return model.Heard{}, errors.New("no success")
	}
	return heardIn(got), nil
}

// idFormat is that of a MusicBrainz ID.
var idFormat = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)

// heardIn gathers the recordings and releases of the results that are alike
// enough, by ID, each release with its best score.
func heardIn(got answer) model.Heard {
	scores := map[string]float64{}
	var out model.Heard
	for _, result := range got.Results {
		if result.Score < minScore {
			continue
		}
		for _, recording := range result.Recordings {
			if idFormat.MatchString(recording.ID) {
				out.Recordings = append(out.Recordings, recording.ID)
			}
			for _, release := range recording.Releases {
				if idFormat.MatchString(release.ID) {
					scores[release.ID] = max(scores[release.ID], result.Score)
				}
			}
		}
	}

	for id, score := range scores {
		out.Releases = append(out.Releases, model.HeardRelease{ID: id, Score: score})
	}
	slices.SortFunc(out.Releases, func(a, b model.HeardRelease) int { return strings.Compare(a.ID, b.ID) })
	slices.Sort(out.Recordings)
	out.Recordings = slices.Compact(out.Recordings)
	return out
}
