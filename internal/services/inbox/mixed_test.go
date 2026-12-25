package inbox

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/services/change"
	"kontor/internal/testkit"
)

// mixedWorld holds auto/Mix, adopted: twelve tracks that are one release by
// their titles, the last tagged with another album (#206).
func mixedWorld(t *testing.T) *waitWorld {
	t.Helper()
	w := newWait(t)
	var tracks []string
	for i := 1; i <= 12; i++ {
		n, title, album := fmt.Sprint(i), fmt.Sprintf("Song %02d", i), "Fog"
		if i == 12 {
			album = "Sea"
		}
		tracks = append(tracks, `{"id":"t`+n+`","position":`+n+`,"number":"`+n+`","title":"`+title+`","recording":{"id":"r`+n+`","title":"`+title+`"},`+byAnn+`}`)
		testkit.Audio(t, w.inInbox(fmt.Sprintf("auto/Mix/%02d.flac", i)), model.Tags{"ALBUM": {album}, "ARTIST": {"Ann"}, "ALBUMARTIST": {"Ann"}, "TITLE": {title}, "TRACKNUMBER": {n}})
	}
	w.answers = map[string]string{
		"/release":          `{"releases":[{"id":"` + foggy + `","score":100,"title":"Fog","date":"2001","track-count":12,` + byAnn + `}]}`,
		"/release/" + foggy: `{"id":"` + foggy + `","title":"Fog","date":"2001",` + byAnn + `,"media":[{"position":1,"track-count":12,"tracks":[` + strings.Join(tracks, ",") + `]}]}`,
	}
	must(t, change.Libraries{model.MusicLibrary: w.changes}.Adopt(model.MusicLibrary))
	return w
}

// stays checks that two passes import nothing of the mixed folder and know it
// is mixed.
func (w *waitWorld) stays(t *testing.T) {
	t.Helper()
	w.pass(t, quietNow())
	w.pass(t, quietNow())
	if row := w.row(t, "auto/Mix"); w.audioIn(t) != 0 || !mixed(row) {
		t.Errorf("%d imported, problem %q, albums %v", w.audioIn(t), row.Problem, row.Albums)
	}
}

// After a search that could not read the folder its albums are not known, and
// a search asked for reads them and the damage anew.
func TestMixedAfterReadError(t *testing.T) {
	testkit.AsUser(t, func(t *testing.T) {
		w := mixedWorld(t)
		hidden := w.inInbox("auto/Mix/.sync")
		must(t, os.Mkdir(hidden, 0o755))
		testkit.Close(t, hidden)
		w.pass(t, quietNow())
		if row := w.row(t, "auto/Mix"); row.Problem == "" || row.Albums != nil {
			t.Errorf("problem %q, albums %v", row.Problem, row.Albums)
		}

		must(t, os.Chmod(hidden, 0o755))
		must(t, w.searchLocked(context.Background(), w.row(t, "auto/Mix")))
		if row := w.row(t, "auto/Mix"); row.Problem != "" || !mixed(row) || row.Damaged == nil {
			t.Errorf("asked: problem %q, albums %v, damaged %v", row.Problem, row.Albums, row.Damaged)
		}
		w.stays(t)
	})
}

// A row stored with no albums, as after such a search before, is read anew.
func TestMixedStoredAsNone(t *testing.T) {
	w := mixedWorld(t)
	must(t, w.Pass(context.Background(), quietNow(), OnlySearch))
	row := w.row(t, "auto/Mix")
	row.Albums = []model.Group{}
	must(t, w.matches.Set(row))
	w.stays(t)
}

// A search asked for after a problem keeps what the sound told before, while
// it cannot be asked about (E-16).
func TestSearchAfterProblemKeepsHeard(t *testing.T) {
	w, _ := newEars(t)
	w.files(t, "prepare/Bare", 1, nil)
	w.pass(t, quietNow())
	w.prints.refused.Store(true)
	row := w.row(t, "prepare/Bare")
	row.Problem = "preview: no space left"
	must(t, w.matches.Set(row))

	must(t, w.searchLocked(context.Background(), w.row(t, "prepare/Bare")))
	if row := w.row(t, "prepare/Bare"); len(row.Candidates) != 1 || row.Problem != "" {
		t.Errorf("problem %q, %d releases", row.Problem, len(row.Candidates))
	}
}
