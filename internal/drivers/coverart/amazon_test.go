package coverart

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/gif"
	"image/jpeg"
	"io"
	"net/http"
	"strings"
	"testing"

	"golang.org/x/time/rate"
)

const amazon = "https://m.media-amazon.com/images/I/f.jpg"

func jpegOf(t *testing.T, width int) string {
	t.Helper()
	var out bytes.Buffer
	if err := jpeg.Encode(&out, image.NewGray(image.Rect(0, 0, width, 10)), nil); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// moved answers each address with the next one, the last with a picture.
type moved struct {
	to    map[string]string
	body  string
	asked []string
}

func (m *moved) RoundTrip(req *http.Request) (*http.Response, error) {
	m.asked = append(m.asked, req.URL.String())
	res := &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Request: req, Body: io.NopCloser(strings.NewReader(m.body))}
	if next := m.to[req.URL.String()]; next != "" {
		res.StatusCode = http.StatusFound
		res.Header.Set("Location", next)
	}
	return res, nil
}

func load(m *moved, address string) ([]byte, error) {
	c := New(&http.Client{Transport: m}, "test")
	c.amazon.limiter.SetLimit(rate.Inf)
	return c.Amazon(context.Background(), address)
}

func TestCover(t *testing.T) {
	picture := jpegOf(t, 10)
	m := &moved{body: picture, to: map[string]string{amazon: "https://images-eu.ssl-images-amazon.com/f.jpg"}}
	if got, err := load(m, amazon); err != nil || string(got) != picture || len(m.asked) != 2 {
		t.Errorf("%d bytes, %v, asked %q", len(got), err, m.asked)
	}
}

// Nobody but Amazon is asked, whatever an answer or a redirect says.
func TestCoverElsewhere(t *testing.T) {
	for _, bad := range []string{
		"", "f.jpg", "http://m.media-amazon.com/f.jpg", "https://192.168.0.1/f.jpg", "https://m.media-amazon.com.evil.example/f.jpg",
		"https://m.media-amazon.com:8443/f.jpg", "https://a@m.media-amazon.com/f.jpg", "file:///etc/passwd", "https://m.media-amazon.com\x00/",
	} {
		m := &moved{body: jpegOf(t, 10)}
		if _, err := load(m, bad); !errors.Is(err, ErrPicture) || m.asked != nil {
			t.Errorf("%q: %v, asked %q", bad, err, m.asked)
		}
		if bad == "" || strings.Contains(bad, "\x00") {
			continue // no redirect
		}
		m.to = map[string]string{amazon: bad}
		if bad == "f.jpg" {
			continue // beside the first: still Amazon
		}
		if _, err := load(m, amazon); !errors.Is(err, ErrPicture) || len(m.asked) != 1 {
			t.Errorf("redirect to %q: %v, asked %q", bad, err, m.asked)
		}
	}
	m := &moved{to: map[string]string{amazon: amazon}}
	if _, err := load(m, amazon); !errors.Is(err, ErrPicture) || len(m.asked) != redirects+1 {
		t.Errorf("in circles: %v, asked %d times", err, len(m.asked))
	}
}

func TestCoverIsNone(t *testing.T) {
	var moving bytes.Buffer
	if err := gif.Encode(&moving, image.NewGray(image.Rect(0, 0, 9, 9)), nil); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"a page": "<html>", "nothing": "", "a GIF": moving.String(), "too wide": jpegOf(t, maxSide+1), "too long": jpegOf(t, 10) + strings.Repeat("x", maxPicture),
	} {
		if got, err := load(&moved{body: body}, amazon); !errors.Is(err, ErrPicture) || got != nil {
			t.Errorf("%s: %d bytes, %v", name, len(got), err)
		}
	}
}
