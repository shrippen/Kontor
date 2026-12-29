// Package notify sends a message to an Apprise API or a webhook (B-04).
// The address is a secret: no error of this package holds it.
package notify

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/time/rate"
)

const (
	timeout = 10 * time.Second
	// perSecond is what a target gets at most.
	perSecond = 1

	// apprisePath precedes the key in an Apprise address: …/notify/<key>.
	apprisePath = "notify"
	appriseType = "info"
)

// ErrUnsure means a message failed that may still have come.
var ErrUnsure = errors.New("it may have come all the same")

var errNoTarget = errors.New("answered 204: Apprise has no targets under this key")

var errAddress = errors.New("the address of the notifications is no http or https address")

// Client sends to one target. It does not use drivers/outside: it follows no
// redirect, posts JSON over a connection used once and reads no answer.
type Client struct {
	address string
	apprise bool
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
		http:    &own,
		limiter: rate.NewLimiter(rate.Limit(perSecond), 1),
	}, nil
}

// Send delivers one message. A failure is ErrUnsure if it may have come.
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

	// A connection is used once: on a kept one that broke, nobody could tell
	// whether the message went out.
	req.Close = true
	var written atomic.Bool
	trace := httptrace.ClientTrace{WroteRequest: func(info httptrace.WroteRequestInfo) { written.Store(info.Err == nil) }}

	resp, err := c.http.Do(req.WithContext(httptrace.WithClientTrace(ctx, &trace)))
	if err != nil && written.Load() {
		return fmt.Errorf("%w: %w", ErrUnsure, cause(err))
	}
	if err != nil {
		return cause(err)
	}
	defer resp.Body.Close()
	return c.verdict(resp.StatusCode)
}

// verdict reads the status of an answer. Its text stays out: it may repeat
// the address, in any encoding.
func (c *Client) verdict(status int) error {
	switch {
	case c.apprise && status == http.StatusNoContent:
		return errNoTarget
	case status >= http.StatusOK && status < http.StatusMultipleChoices:
		return nil
	// Apprise: at least one of several targets failed.
	case status == http.StatusFailedDependency,
		// Taken, then the server or the one behind it broke.
		status == http.StatusInternalServerError, status == http.StatusBadGateway, status == http.StatusGatewayTimeout:
		return fmt.Errorf("answered %d: %w", status, ErrUnsure)
	}
	return fmt.Errorf("answered %d", status)
}

// cause says why a request failed, in words of its own: those of net/http
// name the address or repeat a header of the answer.
func cause(err error) error {
	for _, known := range []error{context.Canceled, context.DeadlineExceeded} {
		if errors.Is(err, known) {
			return known
		}
	}
	var refused syscall.Errno
	var unknown *net.DNSError
	var certificate *tls.CertificateVerificationError
	switch {
	case errors.As(err, &refused):
		return refused // e.g. connection refused
	case errors.As(err, &unknown):
		return errors.New("the host is not found")
	case errors.As(err, &certificate):
		return errors.New("the certificate is not trusted")
	}
	return errors.New("no valid answer")
}
