package web_test

import (
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/services/albumcare"
)

// wantSaid wants the sentence on the page, the words only folded.
func wantSaid(t *testing.T, body, said string) {
	t.Helper()
	for _, want := range []string{said, ">Meldung im Original</summary>"} {
		if !strings.Contains(body, want) {
			t.Errorf("%q missing:\n%s", want, open(body))
		}
	}
}

// A run that could not go on says why, in one box, also while it is watched.
func TestPlainRun(t *testing.T) {
	w := manyAlbums(t)
	w.send(t, url.Values{"a.LABEL": {"New"}})
	preview := w.stage(t, albumcare.StagePlanned)
	if err := os.Rename(w.dir, w.dir+".away"); err != nil {
		t.Fatal(err)
	}
	body := w.write(t, preview)

	wantSaid(t, body, "Ein Musikordner fehlt")
	if strings.Count(body, "callout callout-warn") != 1 {
		t.Errorf("a box in a box:\n%s", open(body))
	}
	if _, state := get(t, w.server, "/durchgang/stand", "de"); !strings.Contains(state, "Ein Musikordner fehlt") {
		t.Errorf("state: %s", state)
	}
}

// A refused undo is said in the list of the history.
func TestPlainRefusedUndo(t *testing.T) {
	w := newTrashWorld(t)
	id := w.deleted(t, model.StateApplied, "gone", "1.flac", "2.flac")
	w.put(t, "gone/1.flac")
	w.count(t)
	if got := post(t, w.server, "/verlauf/"+strconv.FormatInt(id, 10)+"/zuruecknehmen", url.Values{"confirm": {"1"}}, "same-origin"); got != http.StatusSeeOther {
		t.Fatalf("undo: %d", got)
	}

	for _, path := range []string{"/verlauf", "/papierkorb"} {
		var body string
		until(t, func() bool {
			_, body = get(t, w.server, path, "de")
			return strings.Contains(body, "callout-warn")
		})
		wantSaid(t, body, "nicht mehr im Papierkorb")
	}
}
