package coverart

import (
	"context"
	"net/http"
	"testing"
	"time"

	"golang.org/x/time/rate"
)

// A redirect is a request too: it waits its turn.
func TestCoverPace(t *testing.T) {
	const beat = 40 * time.Millisecond
	m := &moved{to: map[string]string{amazon: amazon}}
	c := New(&http.Client{Transport: m}, "test")
	c.amazon.limiter.SetLimit(rate.Every(beat))
	start := time.Now()
	c.Amazon(context.Background(), amazon)
	if took := time.Since(start); took < redirects*beat {
		t.Errorf("%d requests in %v", len(m.asked), took)
	}
}
