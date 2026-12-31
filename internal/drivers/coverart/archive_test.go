package coverart

import (
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/time/rate"

	"kontor/internal/model"
)

const (
	releaseAt = "https://coverartarchive.org/release/r/front-1200"
	groupAt   = "https://coverartarchive.org/release-group/g/front-1200"
	stored    = "https://archive.org/download/x/f.jpg"
	node      = "https://ia800000.us.archive.org/1/items/x/f.jpg"
)

// served answers each address as told: with a redirect, a status or a picture.
type served struct {
	to     map[string]string
	status map[string]int
	body   string
	asked  []string
	agents []string
}

func (s *served) RoundTrip(req *http.Request) (*http.Response, error) {
	at := req.URL.String()
	s.asked, s.agents = append(s.asked, at), append(s.agents, req.UserAgent())
	res := &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Request: req, Body: io.NopCloser(strings.NewReader(s.body))}
	if status := s.status[at]; status != 0 {
		res.StatusCode = status
	}
	if next := s.to[at]; next != "" {
		res.StatusCode = http.StatusTemporaryRedirect
		res.Header.Set("Location", next)
	}
	return res, nil
}

func fetch(s *served, group string) ([]byte, error) {
	c := New(&http.Client{Transport: s}, "test")
	c.archive.limiter.SetLimit(rate.Inf)
	return c.Front(context.Background(), "r", group)
}

// The archive redirects to its store, there by http too: asked by https.
func TestFront(t *testing.T) {
	picture := jpegOf(t, 10)
	s := &served{body: picture, to: map[string]string{releaseAt: "http://archive.org/download/x/f.jpg", stored: node}}
	got, err := fetch(s, "g")
	if err != nil || string(got) != picture || !slices.Equal(s.asked, []string{releaseAt, stored, node}) {
		t.Errorf("%d bytes, %v, asked %q", len(got), err, s.asked)
	}
	if !slices.Equal(s.agents, []string{"kontor/test", "kontor/test", "kontor/test"}) {
		t.Errorf("as %q", s.agents)
	}
}

// A release without one has that of its group asked for, once.
func TestFrontOfGroup(t *testing.T) {
	s := &served{body: jpegOf(t, 10), status: map[string]int{releaseAt: http.StatusNotFound}}
	if got, err := fetch(s, "g"); err != nil || got == nil || !slices.Equal(s.asked, []string{releaseAt, groupAt}) {
		t.Errorf("%d bytes, %v, asked %q", len(got), err, s.asked)
	}
}

// No picture is no error.
func TestFrontAbsent(t *testing.T) {
	for group, want := range map[string][]string{"g": {releaseAt, groupAt}, "": {releaseAt}} {
		s := &served{status: map[string]int{releaseAt: http.StatusNotFound, groupAt: http.StatusNotFound}}
		if got, err := fetch(s, group); err != nil || got != nil || !slices.Equal(s.asked, want) {
			t.Errorf("%q: %d bytes, %v, asked %q", group, len(got), err, s.asked)
		}
	}
}

// Anything but 404 ends the search.
func TestFrontFails(t *testing.T) {
	for _, status := range []int{http.StatusTooManyRequests, http.StatusServiceUnavailable} {
		s := &served{status: map[string]int{releaseAt: status}}
		if got, err := fetch(s, "g"); !errors.Is(err, model.ErrTooMany) || got != nil || len(s.asked) != 1 {
			t.Errorf("%d: %v, asked %q", status, err, s.asked)
		}
	}
	for name, body := range map[string]string{"a page": "<html>", "too long": jpegOf(t, 10) + strings.Repeat("x", maxPicture), "too wide": jpegOf(t, maxSide+1)} {
		if got, err := fetch(&served{body: body}, "g"); !errors.Is(err, ErrPicture) || got != nil {
			t.Errorf("%s: %d bytes, %v", name, len(got), err)
		}
	}
}

// Only the archive is asked, whatever a redirect says.
func TestFrontElsewhere(t *testing.T) {
	for _, bad := range []string{
		"https://192.168.0.1/f.jpg", "http://192.168.0.1/f.jpg", "https://archive.org.evil.example/f.jpg", "https://evilarchive.org/f.jpg",
		"https://archive.org:8443/f.jpg", "https://a@archive.org/f.jpg", "file:///etc/passwd", "https://m.media-amazon.com/f.jpg",
	} {
		s := &served{body: jpegOf(t, 10), to: map[string]string{releaseAt: bad}}
		if _, err := fetch(s, "g"); !errors.Is(err, ErrPicture) || len(s.asked) != 1 {
			t.Errorf("redirect to %q: %v, asked %q", bad, err, s.asked)
		}
	}
	s := &served{to: map[string]string{releaseAt: stored, stored: releaseAt}}
	if _, err := fetch(s, "g"); !errors.Is(err, ErrPicture) || len(s.asked) != redirects+1 {
		t.Errorf("in circles: %v, asked %d times", err, len(s.asked))
	}
}

// The fallback waits its turn too, and a cancel ends the wait.
func TestFrontCancelled(t *testing.T) {
	s := &served{status: map[string]int{releaseAt: http.StatusNotFound}}
	c := New(&http.Client{Transport: s}, "test")
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if got, err := c.Front(ctx, "r", "g"); err == nil || got != nil || len(s.asked) != 1 {
		t.Errorf("%d bytes, %v, asked %q", len(got), err, s.asked)
	}
}

// slow answers 404 after a while, if it is still wanted.
type slow struct {
	after time.Duration
	asked int
}

func (s *slow) RoundTrip(req *http.Request) (*http.Response, error) {
	s.asked++
	select {
	case <-req.Context().Done():
		return nil, req.Context().Err()
	case <-time.After(s.after):
	}
	return &http.Response{StatusCode: http.StatusNotFound, Request: req, Body: io.NopCloser(strings.NewReader(""))}, nil
}

// Release and group share one deadline: each alone would be in time.
func TestFrontDeadline(t *testing.T) {
	s := &slow{after: 150 * time.Millisecond}
	c := New(&http.Client{Transport: s}, "test")
	c.archive.limiter.SetLimit(rate.Inf)
	c.deadline = 250 * time.Millisecond
	if got, err := c.Front(context.Background(), "r", "g"); !errors.Is(err, context.DeadlineExceeded) || got != nil || s.asked != 2 {
		t.Errorf("%d bytes, %v, asked %d times", len(got), err, s.asked)
	}
}

// The pages know this error by its words (web/plain.go).
func TestBusyWords(t *testing.T) {
	s := &served{status: map[string]int{releaseAt: http.StatusTooManyRequests}}
	if _, err := fetch(s, "g"); err == nil || err.Error() != "cover of release r: too many requests" {
		t.Error(err)
	}
}
