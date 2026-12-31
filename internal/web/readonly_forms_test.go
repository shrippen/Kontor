package web

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"kontor/internal/i18n"
	"kontor/internal/model"
	"kontor/internal/services/inbox"
	"kontor/internal/services/waiting"
)

// Read-only, the zero value of their data, the pages of an entry and of a
// pairing ask for no preview, which would be refused.
func TestReadOnlyNoPreview(t *testing.T) {
	known := model.StoredDraft{Checked: time.Now(), Known: []model.Candidate{{ReleaseID: "other"}}}
	entry := entryData{Page: waiting.Page{Folder: "preview/Fog", There: true, StoredDraft: known}, Entered: "id"}
	paired := pairingView{PairView: inbox.PairView{Pairing: model.Pairing{Folder: "preview/Fog", Release: "id"}, State: inbox.PairReady}}
	expired := paired
	expired.State = inbox.PairExpired

	for name, c := range map[string]struct {
		page  string
		data  any
		forms []string
	}{
		"entry":   {"eintragen", entry, []string{`action="/eingang/vorschau"`}},
		"pairing": {"zuordnen", paired, []string{`action="/eingang/zuordnen/vorschau"`, `>Vorschau erstellen<`}},
		"expired": {"zuordnen", expired, []string{`action="/eingang/zuordnen"`}},
	} {
		var out bytes.Buffer
		if err := parse()[c.page].Execute(&out, view{Page: c.page, Lang: i18n.Lang("de"), Data: c.data}); err != nil {
			t.Fatal(err)
		}
		for _, form := range c.forms {
			if strings.Contains(out.String(), form) {
				t.Errorf("%s: %s", name, form)
			}
		}
		if !strings.Contains(out.String(), "Es wird nichts eingelagert.") {
			t.Errorf("%s: no reason:\n%s", name, out.String())
		}
	}
}
