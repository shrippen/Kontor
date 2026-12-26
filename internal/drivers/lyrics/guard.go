package lyrics

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
)

// maxAnswer is the most an answer of a source may be.
const maxAnswer = 4 << 20

// hosts are those of wrtag's clients (lyrics/source_*.go of the fork); no
// other is asked.
var hosts = []string{"lrclib.net", "lrc.red", "api.lrcmux.dev", "unison.boidu.dev", "genius.com", "www.musixmatch.com"}

var (
	errHost   = errors.New("not a host of the lyric sources")
	errTooBig = fmt.Errorf("an answer of more than %d bytes", maxAnswer)
)

// guarded asks by https the hosts of the sources alone, and reads no more than
// maxAnswer. It is the transport, so each hop of a redirect passes it. next nil
// is the default transport.
type guarded struct{ next http.RoundTripper }

func (g guarded) RoundTrip(req *http.Request) (*http.Response, error) {
	// Host has the port, if one is named: none is.
	if at := req.URL; at.Scheme != "https" || at.User != nil || !slices.Contains(hosts, at.Host) {
		return nil, fmt.Errorf("%w: %s://%s", errHost, at.Scheme, at.Host)
	}
	next := g.next
	if next == nil {
		next = http.DefaultTransport
	}
	resp, err := next.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	resp.Body = &capped{ReadCloser: resp.Body, left: maxAnswer}
	return resp, nil
}

// capped fails the read that goes past left: an answer cut short would read as
// a whole one.
type capped struct {
	io.ReadCloser
	left int
}

func (c *capped) Read(p []byte) (int, error) {
	// One byte more than is left tells a full answer from a too big one.
	n, err := c.ReadCloser.Read(p[:min(len(p), c.left+1)])
	if n > c.left {
		return c.left, errTooBig
	}
	c.left -= n
	return n, err
}
