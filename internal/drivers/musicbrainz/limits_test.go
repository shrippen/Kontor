package musicbrainz

import (
	"context"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// answers is a MusicBrainz without a network: it answers with these states in
// turn, then with the sample release, and notes when it was asked.
type answers struct {
	states []int
	body   string
	since  time.Time
	asked  []time.Duration
}

func (a *answers) RoundTrip(*http.Request) (*http.Response, error) {
	a.asked = append(a.asked, time.Since(a.since))
	status, body := http.StatusOK, a.body
	if len(a.states) > 0 {
		status, body, a.states = a.states[0], "", a.states[1:]
	}
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
}

// through sends the requests of this test to a transport of its own.
func through(t *testing.T, transport http.RoundTripper) {
	before := http.DefaultTransport
	http.DefaultTransport = transport
	t.Cleanup(func() { http.DefaultTransport = before })
}

// MusicBrainz allows one request a second, and a busy one is left alone longer
// each time. The clock is the test's: nothing waits.
func TestNewLimits(t *testing.T) {
	busy := []int{http.StatusServiceUnavailable, http.StatusServiceUnavailable}
	const s = time.Second
	for name, c := range map[string]struct {
		pause func(*Client) // nil: as New has it
		want  []time.Duration
	}{
		"busy, then two releases": {want: []time.Duration{0, 2 * s, 6 * s, 7 * s}},
		// The limit holds for the tries too, however short the pause.
		"no pause": {func(c *Client) { c.pause = 0 }, []time.Duration{0, s, 2 * s, 3 * s}},
	} {
		t.Run(name, func(t *testing.T) {
			body := sample(t)
			synctest.Test(t, func(t *testing.T) {
				server := &answers{states: slices.Clone(busy), body: body, since: time.Now()}
				client := New("http://musicbrainz.test/", "test")
				through(t, server)
				if c.pause != nil {
					c.pause(client)
				}

				for range 2 {
					if _, err := client.Release(context.Background(), id); err != nil {
						t.Fatal(err)
					}
				}
				if !slices.Equal(server.asked, c.want) {
					t.Errorf("asked at %v, want %v", server.asked, c.want)
				}
			})
		})
	}
}
