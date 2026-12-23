// Package notify sends a message to an Apprise API or a webhook (B-04).
// The address is a secret: no error of this package holds it.
package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/time/rate"
)

const (
	timeout = 10 * time.Second
	// perSecond is what a target gets at most.
	perSecond = 1

	// Of a refusal's answer, maxRead bytes are read and quoteLength
	// characters repeated.
	maxRead     = 4 << 10
	quoteLength = 200

	// apprisePath precedes the key in an Apprise address: …/notify/<key>.
	apprisePath = "notify"
	appriseType = "info"
	hidden      = "***"
)

var errAddress = errors.New("the address of the notifications is no http or https address")

// Client sends to one target.
type Client struct {
	address string
	apprise bool
	secrets *strings.Replacer
	http    *http.Client
	limiter *rate.Limiter
}

// New returns a client. A nil client is a plain one; redirects are never
// followed and every request has a timeout.
func New(address string, client *http.Client) (*Client, error) {
	link, err := url.Parse(address)
	if err != nil || link.Host == "" || (link.Scheme != "http" && link.Scheme != "https") {
		return nil, errAddress // url's error would name the address
	}
	if client == nil {
		client = &http.Client{}
	}

	own := *client // the caller's stays as it is
	own.Timeout = timeout
	own.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	parts := strings.Split(strings.Trim(link.Path, "/"), "/")
	return &Client{
		address: address,
		apprise: len(parts) > 1 && parts[len(parts)-2] == apprisePath,
		secrets: secrets(address, link),
		http:    &own,
		limiter: rate.NewLimiter(rate.Limit(perSecond), 1),
	}, nil
}

// secrets hides what a server may repeat of the address: all of it, the
// last part of the path, the values of the query and a password.
func secrets(address string, link *url.URL) *strings.Replacer {
	found := []string{address}
	for _, path := range []string{link.Path, link.EscapedPath()} {
		path = strings.TrimRight(path, "/")
		found = append(found, path[strings.LastIndex(path, "/")+1:])
	}
	for _, values := range link.Query() {
		found = append(found, values...)
	}
	if password, ok := link.User.Password(); ok {
		found = append(found, password)
	}

	var pairs []string
	for _, secret := range found {
		if secret != "" {
			pairs = append(pairs, secret, hidden)
		}
	}
	return strings.NewReplacer(pairs...)
}

// Send delivers one message; any 2xx answer is success.
func (c *Client) Send(ctx context.Context, title, text string) error {
	if err := c.post(ctx, c.message(title, text)); err != nil {
		return fmt.Errorf("send notification: %w", err)
	}
	return nil
}

// message is the body the kind of target reads.
func (c *Client) message(title, text string) map[string]string {
	if c.apprise {
		return map[string]string{"title": title, "body": text, "type": appriseType}
	}
	return map[string]string{"title": title, "text": text}
}

func (c *Client) post(ctx context.Context, message map[string]string) error {
	body, err := json.Marshal(message)
	if err != nil {
		return err
	}
	if err := c.limiter.Wait(ctx); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.address, bytes.NewReader(body))
	if err != nil {
		return errAddress
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return c.cause(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= http.StatusOK && resp.StatusCode < http.StatusMultipleChoices {
		return nil
	}
	// A body that breaks off still says something: the status counts.
	answer, _ := io.ReadAll(io.LimitReader(resp.Body, maxRead))
	return fmt.Errorf("answered %d: %s", resp.StatusCode, c.quote(string(answer)))
}

// cause keeps of a failed request what does not name the address: *url.Error
// does, and net/http may quote a header of the answer.
func (c *Client) cause(err error) error {
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		err = urlErr.Err
	}
	for _, known := range []error{context.Canceled, context.DeadlineExceeded} {
		if errors.Is(err, known) {
			return known
		}
	}
	return errors.New(c.quote(err.Error()))
}

// quote hides the secrets before it cuts, so no half of one is left over.
func (c *Client) quote(text string) string {
	runes := []rune(c.secrets.Replace(text))
	return string(runes[:min(len(runes), quoteLength)])
}
