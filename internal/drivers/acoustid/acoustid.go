// Package acoustid asks AcoustID which releases and recordings a fingerprint
// is known from.
package acoustid

import (
	"cmp"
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

// errTooLong is an answer over maxAnswer.
var errTooLong = errors.New("answer too long")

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
	got, err := c.ask(ctx, fingerprint, length, "recordings releases")
	if err != nil {
		return model.Heard{}, err
	}
	return heardIn(got), nil
}

// Identify returns the recordings a sound of this length is, with their names:
// one hit per result that is alike enough, the most alike first.
func (c *Client) Identify(ctx context.Context, fingerprint string, length time.Duration) ([]model.SoundHit, error) {
	// Release groups tell live from studio. Without "compress": the server
	// trips over it where a recording has no release group.
	got, err := c.ask(ctx, fingerprint, length, "recordings releasegroups")
	if errors.Is(err, errTooLong) {
		return nil, nil // as long the next time: it must not end every night here
	}
	if err != nil {
		return nil, err
	}
	return hitsIn(got), nil
}

// ask sends a lookup that wants meta; the answer for a file AcoustID cannot
// take is empty.
func (c *Client) ask(ctx context.Context, fingerprint string, length time.Duration, meta string) (answer, error) {
	data, status, err := c.post(ctx, url.Values{
		"client":      {c.key},
		"user":        {c.user},
		"duration":    {strconv.Itoa(int(math.Round(length.Seconds())))},
		"fingerprint": {fingerprint},
		"meta":        {meta},
	})
	if err != nil {
		return answer{}, fmt.Errorf("acoustid: %w", err)
	}
	got, err := read(data, status)
	if err != nil {
		return answer{}, fmt.Errorf("acoustid: %w", err)
	}
	return got, nil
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
		return nil, 0, fmt.Errorf("%w: over %d bytes", errTooLong, maxAnswer)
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
			ID       string  `json:"id"`
			Title    string  `json:"title"`
			Duration float64 `json:"duration"` // seconds
			Artists  []struct {
				Name string `json:"name"`
			} `json:"artists"`
			ReleaseGroups []struct {
				Secondary []string `json:"secondarytypes"`
			} `json:"releasegroups"`
			Releases []struct {
				ID string `json:"id"`
			} `json:"releases"`
		} `json:"recordings"`
	} `json:"results"`
}

// read takes an answer apart. Errors come as
// {"status":"error","error":{"code":4,"message":"..."}}; the message is left
// out: it could repeat the key.
func read(data []byte, status int) (answer, error) {
	var got answer
	err := json.Unmarshal(data, &got)

	switch code := got.Error.Code; {
	case code == codeKey, code == codeUserKey, code == codeNoUserKey:
		return answer{}, fmt.Errorf("%w: error %d", model.ErrKeyRefused, code)
	case code == codeFingerprint, code == codeLength: // about this file, now and later
		return answer{}, nil
	case code != 0:
		return answer{}, fmt.Errorf("error %d", code)
	case status != http.StatusOK:
		return answer{}, fmt.Errorf("status %d", status)
	case err != nil:
		return answer{}, errors.New("unreadable answer")
	case got.Status != statusOK:
		return answer{}, errors.New("no success")
	}
	return got, nil
}

// hitsIn lists the results that are alike enough with their recordings.
func hitsIn(got answer) []model.SoundHit {
	var out []model.SoundHit
	for _, result := range got.Results {
		if result.Score < minScore {
			continue
		}
		hit := model.SoundHit{Score: result.Score}
		for _, r := range result.Recordings {
			if !idFormat.MatchString(r.ID) {
				continue
			}
			one := model.SoundRecording{ID: r.ID, Title: r.Title, Length: time.Duration(r.Duration * float64(time.Second))}
			for _, artist := range r.Artists {
				one.Artists = append(one.Artists, artist.Name)
			}
			for _, group := range r.ReleaseGroups {
				one.Groups = append(one.Groups, group.Secondary)
			}
			hit.Recordings = append(hit.Recordings, one)
		}
		out = append(out, hit)
	}
	slices.SortStableFunc(out, func(a, b model.SoundHit) int { return cmp.Compare(b.Score, a.Score) })
	return out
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
