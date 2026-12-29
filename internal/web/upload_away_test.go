package web_test

import (
	"errors"
	"net/http"
	"os"
	"testing"
)

// An upload into the empty mount point of the inbox is refused with a sentence
// of its own, and nothing is written there (#395).
func TestUploadInboxAway(t *testing.T) {
	a, server := bookSite(t)
	first := bookForm(novelsName, "preview", "Fog", "01.mp3=one")
	if code, why := sendForm(t, server, first, nil); code != http.StatusSeeOther || why != "done" {
		t.Fatalf("first: %d %q", code, why)
	}
	if err := errors.Join(os.RemoveAll(a.inbox), os.Mkdir(a.inbox, 0o755)); err != nil {
		t.Fatal(err)
	}

	for name, body := range map[string]string{
		"music": formOf("auto", "Rain", "01.mp3=one"),
		"book":  bookForm(novelsName, "preview", "Rain", "01.mp3=one"),
		"ZIP":   formOf("auto", "", "Rain.zip="+zipOf(t, "01.mp3=one")),
	} {
		if code, why := sendForm(t, server, body, nil); code != http.StatusSeeOther || why != "away" {
			t.Errorf("%s: %d %q", name, code, why)
		}
		if left, err := os.ReadDir(a.inbox); err != nil || len(left) != 0 {
			t.Errorf("%s wrote %v %v", name, left, err)
		}
	}
	a.page(t, "/eingang?hochgeladen=away", "Ist seine Platte eingehängt?")
}
