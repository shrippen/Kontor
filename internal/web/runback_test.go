package web_test

import (
	"net/url"
	"strconv"
	"strings"
	"testing"

	"kontor/internal/services/albumcare"
)

// While another run goes on, the question says so, not that nothing is left of
// the run asked for.
func TestRunBackWhileBusy(t *testing.T) {
	w := manyAlbums(t)
	w.write(t, w.stageAfter(t, url.Values{"a.LABEL": {"New"}}))
	run := strconv.FormatInt(w.care.Many().Run, 10)
	hold := make(chan struct{})
	t.Cleanup(func() { close(hold) })
	wait := func(int64) error { <-hold; return nil }
	if err := w.care.AskTasks(albumcare.ForWords, []albumcare.Task{{Folder: "Ann/[2001] Fog", Do: wait}}); err != nil {
		t.Fatal(err)
	}

	_, body := postBody(t, w.server, "/durchgang/zurueck", url.Values{"durchgang": {run}})
	if !strings.Contains(body, albumcare.ErrBusy.Error()) {
		t.Error(body)
	}
}

// The question about a run of moves warns of a later move that had better go
// back first, as that of a single change does.
func TestRunBackSaysNewer(t *testing.T) {
	w := manyAlbums(t)
	w.write(t, w.move(t, url.Values{"wahl": {"1"}}))
	run := strconv.FormatInt(w.care.Many().Run, 10)
	w.write(t, w.stageAfter(t, url.Values{"a.ALBUMARTIST": {"Bo"}}))
	w.write(t, w.move(t, url.Values{"album": w.care.Many().Movable}))

	_, body := postBody(t, w.server, "/durchgang/zurueck", url.Values{"durchgang": {run}})
	inOrder(t, body, "Durchgang zurücknehmen?", "Für diesen Ort gibt es eine neuere Änderung", `href="/verlauf/`)
}
