package web_test

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/services/books"
)

// A book moves to preview after a question, not before, and its page there says
// that nothing is stored by itself.
func TestArrivalLane(t *testing.T) {
	a := newArrivals(t)
	a.serve(t)
	a.page(t, arrivalAt("", fogArrival), "Nach preview verschieben")
	form := url.Values{"folder": {fogArrival}, "lane": {model.LanePreview}}
	moved := filepath.Join(a.inbox, "preview/Audiobooks/#1 Fog?")

	status := post(t, a.server, "/eingang/hoerbuch/verschieben", form, "same-origin")
	if _, err := os.Stat(moved); status != 200 || err == nil {
		t.Fatal("moved unasked", status)
	}
	form.Set("confirm", "1")
	if status = post(t, a.server, "/eingang/hoerbuch/verschieben", form, "same-origin"); status != 303 {
		t.Fatal(status)
	}
	for end := time.Now().Add(time.Minute); ; time.Sleep(time.Millisecond) {
		if _, err := a.books.Arrival(fogArrival); errors.Is(err, books.ErrNoBook) {
			break
		}
		if time.Now().After(end) {
			t.Fatal("not moved")
		}
	}
	a.page(t, arrivalAt("", "preview/Audiobooks/#1 Fog?"), "In preview lagert Kontor nichts selbst ein.", "Nach auto verschieben")
}
