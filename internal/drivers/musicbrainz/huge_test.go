package musicbrainz

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"testing"
	"time"

	"golang.org/x/time/rate"
)

// endless answers with zeros and counts those that are read.
type endless struct{ read int }

const megabyte = 1 << 20

func (e *endless) Read(p []byte) (int, error) {
	if e.read > 200*megabyte {
		return 0, io.EOF
	}
	n := copy(p, bytes.Repeat([]byte{'0'}, len(p)))
	e.read += n
	return n, nil
}

func (e *endless) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(e), Header: http.Header{}}, nil
}

// A broken or foreign server must not fill the memory.
func TestHugeAnswer(t *testing.T) {
	c := New("http://mirror.example", "test")
	c.limiter = rate.NewLimiter(rate.Inf, 1)
	c.pause = time.Millisecond
	body := &endless{}
	c.http.Transport = body
	if _, err := c.get(context.Background(), "http://mirror.example/x"); err == nil {
		t.Error("no error")
	}
	if body.read > 100*megabyte {
		t.Errorf("read %d MiB", body.read/megabyte)
	}
}
