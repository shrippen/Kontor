package inbox

import (
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/services/change"
)

// wideFerry is ferry, and edition another edition of it, as the wider search
// finds them.
const (
	edition     = "99999999-2222-3333-4444-555555555555"
	wideFerry   = `{"id":"` + ferry + `","title":"Night Ferry","track-count":2}`
	wideEdition = `{"id":"` + edition + `","title":"Night Ferry","track-count":2}`
)

// What the wider search guesses waits for the owner; what the sound says is
// imported, whichever of the two or another edition was guessed.
func TestWideImport(t *testing.T) {
	for name, c := range map[string]struct {
		wide     string
		deaf     bool
		imported bool
	}{
		"guessed":                        {wideFerry, true, false},
		"guessed and heard":              {wideFerry, false, true},
		"another edition guessed":        {wideEdition, false, true},
		"another edition, not to hear":   {wideEdition, true, false},
		"nothing guessed, only by ear":   {"", false, true},
		"nothing guessed, nothing heard": {"", true, false},
	} {
		t.Run(name, func(t *testing.T) {
			w, _ := newEars(t)
			if err := (change.Libraries{model.MusicLibrary: w.changes}).Adopt(model.MusicLibrary); err != nil {
				t.Fatal(err)
			}
			w.answers["/release/"+edition] = strings.Replace(w.answers["/release/"+ferry], ferry, edition, 1)
			w.wide = c.wide
			if c.deaf {
				w.deafen()
			}
			w.files(t, "auto/Fer", 2, ferryTags("Night Ferry", "Test Duo"))
			w.pass(t, time.Now().Add(time.Minute))
			if w.imported("auto/Fer") != c.imported {
				t.Errorf("imported %v: %+v", !c.imported, w.row(t, "auto/Fer").Candidates)
			}
		})
	}
}

// What the sound said holds for a release the wider search finds later, when
// the sound cannot be asked about any more.
func TestWideHeardBefore(t *testing.T) {
	w, later := movedSure(t)
	w.wide = wideFerry
	if _, err := w.db.Exec("DELETE FROM answers"); err != nil { // else the empty answer is still known
		t.Fatal(err)
	}
	w.pass(t, later)
	if !w.imported("auto/Fer") {
		t.Errorf("not imported: %+v", w.row(t, "auto/Fer").Candidates)
	}
}
