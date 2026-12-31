// Package outside asks the services of others by HTTP: one request at a time
// at their pace, an answer of bounded size, no redirect to another host and no
// error that names the address, as both may carry a key. What an answer means
// is up to the driver; only what several answers share is read here (Person).
package outside

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"golang.org/x/time/rate"
)

// maxRedirects is how many redirects are followed.
const maxRedirects = 3

var (
	// ErrTooLong is an answer over Rules.Most.
	ErrTooLong = errors.New("answer too long")

	errRedirect = errors.New("redirect refused")
)

// Rules are what a service asks for and how far it is trusted.
type Rules struct {
	Agent     string // the User-Agent
	PerSecond rate.Limit
	Timeout   time.Duration // of a request, if the client brings none
	Most      int           // bytes of an answer
}

// Client asks one service.
type Client struct {
	http  *http.Client
	rules Rules
	pace  *rate.Limiter
}

// New returns a client. A nil http is a plain one with the timeout.
func New(client *http.Client, rules Rules) *Client {
	if client == nil {
		client = &http.Client{Timeout: rules.Timeout}
	}
	own := *client
	c := &Client{http: &own, rules: rules, pace: rate.NewLimiter(rules.PerSecond, 1)}
	own.CheckRedirect = c.follow
	return c
}

// Pace has the requests wait at a limit shared with whoever else asks the
// service.
func (c *Client) Pace(shared *rate.Limiter) { c.pace = shared }

// Limits are the pace and the end of a request, for the tests of the drivers.
func (c *Client) Limits() (rate.Limit, time.Duration) { return c.pace.Limit(), c.http.Timeout }

// follow stays on the host, and never goes down to http: a redirect takes
// along the body or, as Referer, the address. A POST must stay one: 301, 302
// and 303 would drop its form. It is a request like any other.
func (c *Client) follow(next *http.Request, via []*http.Request) error {
	first := via[0].URL
	downgrade := first.Scheme == "https" && next.URL.Scheme != "https"
	away := !strings.EqualFold(next.URL.Host, first.Host) || downgrade
	if away || next.Method != via[0].Method || len(via) > maxRedirects {
		return errRedirect
	}
	return c.pace.Wait(next.Context())
}

// Get asks for an address. The answer comes with whatever status it has; of
// one that is not 200 the data may be cut. Only a redirect that is refused has
// both a status and an error.
func (c *Client) Get(ctx context.Context, address string, header http.Header) (data []byte, status int, err error) {
	data, status, _, err = c.ask(ctx, http.MethodGet, address, header, nil)
	return data, status, err
}

// Fetch is Get for a driver that reads the headers of the answer, e.g.
// Retry-After.
func (c *Client) Fetch(ctx context.Context, address string) (data []byte, status int, answer http.Header, err error) {
	return c.ask(ctx, http.MethodGet, address, nil, nil)
}

// Post sends a form, as Get.
func (c *Client) Post(ctx context.Context, address string, form url.Values) (data []byte, status int, err error) {
	header := http.Header{"Content-Type": {"application/x-www-form-urlencoded"}}
	data, status, _, err = c.ask(ctx, http.MethodPost, address, header, strings.NewReader(form.Encode()))
	return data, status, err
}

func (c *Client) ask(ctx context.Context, method, address string, header http.Header, body io.Reader) ([]byte, int, http.Header, error) {
	if err := c.pace.Wait(ctx); err != nil {
		return nil, 0, nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, address, body)
	if err != nil {
		return nil, 0, nil, withoutAddress(err)
	}
	for name, values := range header {
		req.Header[name] = values
	}
	req.Header.Set("User-Agent", c.rules.Agent)

	res, err := c.http.Do(req)
	// net/http hands out both whenever follow fails, also for want of time.
	if errors.Is(err, errRedirect) && res != nil {
		return nil, res.StatusCode, res.Header, withoutAddress(err)
	}
	if err != nil {
		return nil, 0, nil, withoutAddress(err)
	}
	defer res.Body.Close()

	data, err := Read(res.Body, c.rules.Most)
	if err != nil && res.StatusCode == http.StatusOK {
		return nil, 0, nil, withoutAddress(err)
	}
	return data, res.StatusCode, res.Header, nil
}

// Read reads an answer of at most so many bytes; ErrTooLong comes with none.
func Read(body io.Reader, most int) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(body, int64(most)+1))
	if err != nil {
		return nil, err
	}
	if len(data) > most {
		return nil, fmt.Errorf("%w: over %d bytes", ErrTooLong, most)
	}
	return data, nil
}

// withoutAddress keeps the cause of net/http's error and drops the address
// it quotes, e.g. `Get "https://…&api_key=…": EOF` becomes `EOF`.
func withoutAddress(err error) error {
	quoting := (*url.Error)(nil)
	if !errors.As(err, &quoting) {
		return err
	}
	// A redirect that is no address is quoted once more, as text.
	if strings.Contains(quoting.Err.Error(), "Location header") {
		return errRedirect
	}
	return quoting.Err
}

// Person is someone as the shops of audiobooks name them.
type Person struct {
	Name string `json:"name"`
}

// Names lists people once: Audible repeats some.
func Names(people []Person) []string {
	var out []string
	for _, p := range people {
		if n := strings.TrimSpace(p.Name); n != "" && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}
