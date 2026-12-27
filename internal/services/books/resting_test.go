package books

import (
	"strings"
	"testing"

	"kontor/internal/testkit"
)

// After a copy of the database was put back a sure book waits for the owner too.
func TestRestingTakesNothing(t *testing.T) {
	w, _ := newAuto(t)
	for _, name := range []string{"CD1/1.mp3", "CD2/1.mp3"} {
		testkit.Audio(t, w.path(fogFolder+"/"+name), sureTags())
	}
	if _, err := w.db.Exec("INSERT INTO meta (name, value) VALUES ('resting', '1')"); err != nil {
		t.Fatal(err)
	}
	w.watched(t)
	if got := w.onShelf(t); strings.Contains(got, "Fog") {
		t.Errorf("taken in while resting: %s", got)
	}
	if err := w.changes[novels].EndRest(); err != nil {
		t.Fatal(err)
	}
	w.watched(t)
	if got := w.onShelf(t); !strings.Contains(got, "Fog") {
		t.Errorf("not taken in after: %s", got)
	}
}
