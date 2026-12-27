package inbox

import (
	"testing"
	"time"

	"kontor/internal/db"
	"kontor/internal/model"
	"kontor/internal/services/change"
)

// After a copy of the database was put back a sure album in auto waits until the
// owner says so: he may have taken it back since (A-04).
func TestRestingImportsNothing(t *testing.T) {
	w, _ := newEars(t)
	if err := (change.Libraries{model.MusicLibrary: w.changes}).Adopt(model.MusicLibrary); err != nil {
		t.Fatal(err)
	}
	w.answers["/release"] = `{"releases":[{"id":"` + ferry + `","title":"Night Ferry","track-count":2}]}`
	w.files(t, "auto/Fer", 2, ferryTags("Night Ferry", "Test Duo"))
	if _, err := w.db.Exec("INSERT INTO meta (name, value) VALUES (?, '1')", db.MetaResting); err != nil {
		t.Fatal(err)
	}

	now := time.Now().Add(time.Minute)
	w.pass(t, now)
	if w.imported("auto/Fer") {
		t.Fatal("imported while resting")
	}
	if err := w.EndRest(); err != nil {
		t.Fatal(err)
	}
	w.pass(t, now.Add(time.Hour))
	if !w.imported("auto/Fer") {
		t.Errorf("not imported after: %+v", w.row(t, "auto/Fer"))
	}
}
