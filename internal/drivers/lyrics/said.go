package lyrics

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"time"
)

// wrtag's client for LRCLIB returns the text alone, although the answer names
// the album and length of what it is for. Kontor needs both to tell whether a
// text is sure, so it keeps the answer while the client reads it.

// saidKey finds the *said of a request in its context.
type saidKey struct{}

type said struct{ body bytes.Buffer }

// album reads the two fields of LRCLIB's answer; empty for every other source.
func (s *said) album() (string, time.Duration) {
	var answer struct {
		AlbumName string  `json:"albumName"`
		Duration  float64 `json:"duration"`
	}
	if json.Unmarshal(s.body.Bytes(), &answer) != nil {
		return "", 0
	}
	return answer.AlbumName, time.Duration(answer.Duration * float64(time.Second))
}

// listening copies each answer into the said of its request. next nil is the
// default transport.
type listening struct{ next http.RoundTripper }

func (l listening) RoundTrip(req *http.Request) (*http.Response, error) {
	next := l.next
	if next == nil {
		next = http.DefaultTransport
	}
	resp, err := next.RoundTrip(req)
	heard, ok := req.Context().Value(saidKey{}).(*said)
	if err != nil || !ok {
		return resp, err
	}
	resp.Body = struct {
		io.Reader
		io.Closer
	}{io.TeeReader(resp.Body, &heard.body), resp.Body}
	return resp, nil
}
