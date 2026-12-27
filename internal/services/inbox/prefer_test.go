package inbox

import (
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/services/change"
)

// Two editions that match alike and are written differently, without a
// preference to tell them apart: the order of the answer must not decide (#275).
func TestEditionsTied(t *testing.T) {
	const hit = `{"id":"%","title":"Night Ferry","track-count":2}`
	hits := []string{strings.Replace(hit, "%", ferry, 1), strings.Replace(hit, "%", edition, 1)}

	for name, order := range map[string][]string{"as listed": hits, "reversed": {hits[1], hits[0]}} {
		t.Run(name, func(t *testing.T) {
			w, _ := newEars(t)
			if err := (change.Libraries{model.MusicLibrary: w.changes}).Adopt(model.MusicLibrary); err != nil {
				t.Fatal(err)
			}
			other := strings.Replace(w.answers["/release/"+ferry], ferry, edition, 1)
			w.answers["/release/"+edition] = strings.Replace(other, `"JP"`, `"DE"`, 1)
			w.answers["/release"] = `{"releases":[` + strings.Join(order, ",") + `]}`
			w.files(t, "auto/Fer", 2, ferryTags("Night Ferry", "Test Duo"))
			w.pass(t, time.Now().Add(time.Minute))
			if w.imported("auto/Fer") {
				t.Errorf("imported: %+v", w.row(t, "auto/Fer").Candidates)
			}
		})
	}
}
