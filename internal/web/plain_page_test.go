package web_test

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/inbox"
	"kontor/internal/testkit"
)

// otherFerry is a release MusicBrainz does not have.
const otherFerry = "99999999-2222-3333-4444-555555555555"

// The inbox says a failed preview in German and keeps the words folded.
func TestPlainOnTheInbox(t *testing.T) {
	w := originOf(t, "preview/Ferry", ferry)
	watching(t, w.in)
	form := url.Values{"folder": {w.folder}, "other": {otherFerry}}
	if got := post(t, w.server, "/eingang/vorschau", form, "same-origin"); got != http.StatusSeeOther {
		t.Fatalf("preview: %d", got)
	}
	pageHas(t, w.server, "MusicBrainz kennt diese Ausgabe nicht.")
	pageHas(t, w.server, ">Meldung im Original</summary>")
	pageHas(t, w.server, "preview: release "+otherFerry+": MusicBrainz does not know this release")
}

// What keeps the automatic import from a copy of the library is said too.
func TestPlainThere(t *testing.T) {
	sameName := ferry
	sameName.ReleaseID = otherFerry
	for want, found := range map[string]model.Candidate{
		"Diese Ausgabe ist schon in der Bibliothek: „":             ferry,
		"Ein Album gleichen Namens ist schon in der Bibliothek: „": sameName,
	} {
		t.Run(want, func(t *testing.T) {
			w := originOf(t, "preview/Ferry", ferry)
			w.takeIn(ferryRelease)
			w.album()

			folders := w.folders
			for i, title := range []string{"Harbour", "Open Sea"} {
				testkit.Audio(t, filepath.Join(folders[model.RootInbox], "auto/Again", strconv.Itoa(i+1)+".flac"), model.Tags{
					"ALBUM": {"Night Ferry"}, "ALBUMARTIST": {"Test Duo"}, "TITLE": {title}, "TRACKNUMBER": {strconv.Itoa(i + 1)}})
			}
			pass := func(mode inbox.Mode) {
				if err := w.in.Pass(context.Background(), time.Now().Add(2*neverQuiet), mode); err != nil {
					t.Fatal(err)
				}
			}
			pass(inbox.OnlySearch)
			matches := repos.NewMatches(databases[w.server])
			all, err := matches.All()
			if err != nil {
				t.Fatal(err)
			}
			again := all["auto/Again"]
			again.Candidates = []model.Candidate{found}
			if err := matches.Set(again); err != nil {
				t.Fatal(err)
			}
			pass(inbox.AlsoImport)
			pageHas(t, w.server, want)
		})
	}
}

// The page of a failed change says why in German, so does the question before
// going back.
func TestPlainNote(t *testing.T) {
	d := testkit.Database(t)
	c := imported()
	c.State, c.Note = model.StateFailed, "copy library:Ann/Fog/01.flac: write: no space left on device"
	id := logged(t, d, c)
	server := historyOn(t, d)

	_, body := get(t, server, fmt.Sprint("/verlauf/", id), "de")
	for _, want := range []string{"Der Speicherplatz ist voll.", ">Meldung im Original</summary>", c.Note} {
		if !strings.Contains(body, want) {
			t.Errorf("%q missing:\n%s", want, open(body))
		}
	}
}

// The question before going back cannot fold: words that are not known stay.
func TestPlainNoteUnknown(t *testing.T) {
	d := testkit.Database(t)
	c := imported()
	c.State, c.Note = model.StateApplied, "a <note>"
	id := logged(t, d, c)
	server := historyOn(t, d)

	_, asked := postBody(t, server, fmt.Sprint("/verlauf/", id, "/zuruecknehmen"), nil)
	if !strings.Contains(open(asked), "Grund: a &lt;note&gt;") {
		t.Errorf("the reason is gone:\n%s", open(asked))
	}
}
