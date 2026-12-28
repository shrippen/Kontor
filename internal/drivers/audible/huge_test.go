package audible

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type huge struct{}

func (huge) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(strings.Repeat(" ", maxAnswer+1))), Header: http.Header{}}, nil
}

// It did answer: the page must not say that it is away.
func TestHugeAnswer(t *testing.T) {
	c := New(&http.Client{Transport: huge{}})
	if _, err := c.Search(t.Context(), "Ann", "Fog", "de"); !errors.Is(err, ErrAnswer) {
		t.Error(err)
	}
}
