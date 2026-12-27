package web_test

import (
	"context"
	"database/sql"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"kontor/internal/files"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/history"
	"kontor/internal/services/inbox"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// pasts is the history of each server, to have its trash counted.
var pasts = map[*inbox.Service]*history.Service{}

// trashWorld is a server whose trash is counted only when a test says so.
type trashWorld struct {
	server  *httptest.Server
	db      *sql.DB
	log     *repos.Changes
	folders files.Folders
	counts  *jobs.Queue
}

func newTrashWorld(t *testing.T) trashWorld {
	t.Helper()
	d := testkit.Database(t)
	folders := testkit.Folders(t)
	testkit.Audio(t, filepath.Join(folders[model.RootLibrary], "Ann/x/1.flac"), nil) // the music is there
	server, in := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)
	counts := jobs.New()
	pasts[in].UseCounts(counts)
	go queues[in].Serve(t.Context())
	until(t, queues[in].Serving)
	return trashWorld{server: server, db: d, log: repos.NewChanges(d), folders: folders, counts: counts}
}

// deleted stores a deletion from the inbox in this state, with these files.
func (w trashWorld) deleted(t *testing.T, state model.ChangeState, title string, names ...string) int64 {
	t.Helper()
	c := model.Change{Kind: model.ChangeShelve, State: state, Title: title, Folder: "auto/" + title, Created: time.Now()}
	for _, name := range names {
		c.Steps = append(c.Steps, model.Step{Kind: model.StepMove,
			From: model.Place{Root: model.RootInbox, Rel: "auto/" + title + "/" + name},
			To:   model.Place{Root: model.RootTrash, Rel: title + "/" + name}})
	}
	id, err := w.log.Add(c)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func (w trashWorld) put(t *testing.T, names ...string) {
	t.Helper()
	for _, name := range names {
		at := filepath.Join(w.folders[model.RootTrash], name)
		if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(at, []byte("abc"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// count has the trash looked at, once and to the end.
func (w trashWorld) count(t *testing.T) {
	t.Helper()
	get(t, w.server, "/papierkorb", "de") // asks for it
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { w.counts.Serve(ctx); close(done) }()
	until(t, func() bool { return len(w.counts.List()) == 0 })
	cancel()
	<-done
}

// page is the page as the last count has it.
func (w trashWorld) page(t *testing.T, path string) string {
	t.Helper()
	_, body := get(t, w.server, path, "de")
	return body
}

func onPage(t *testing.T, body string, want, not []string) {
	t.Helper()
	for _, one := range want {
		if !strings.Contains(body, one) {
			t.Errorf("%q missing", one)
		}
	}
	for _, one := range not {
		if strings.Contains(body, one) {
			t.Errorf("%q shows", one)
		}
	}
	if t.Failed() {
		_, main, _ := strings.Cut(body, "page-title")
		t.Log(main)
	}
}

const undoOne = `action="/verlauf/1/zuruecknehmen"`

// A change that is not over shows with its state; its files must stay.
func TestTrashOpen(t *testing.T) {
	w := newTrashWorld(t)
	w.deleted(t, model.StateStuck, "fog", "1.flac")
	w.put(t, "fog/1.flac")
	w.count(t)
	onPage(t, w.page(t, "/papierkorb"), []string{`href="/verlauf/1"`, "hängt", "nicht löschen", "1 Datei"}, []string{undoOne, "Ohne eigene Zeile"})
}

// A trash whose folder is gone, while changes have files there, is a problem.
func TestTrashNoFolder(t *testing.T) {
	w := newTrashWorld(t)
	w.deleted(t, model.StateApplied, "fog", "1.flac")
	w.put(t, "fog/1.flac")
	w.count(t)
	if err := os.RemoveAll(w.folders[model.RootTrash]); err != nil {
		t.Fatal(err)
	}
	w.count(t)
	onPage(t, w.page(t, "/papierkorb"), []string{`href="/verlauf/1"`, "Ordner fehlt", "nicht gezählt"}, nil)
}

// An empty trash where the first count expects files may be a disk that is not
// mounted: the page says so, also the next time, until something is there.
func TestTrashAllGone(t *testing.T) {
	const maybe = "ist leer. Hast du ihn nicht geleert"
	w := newTrashWorld(t)
	w.deleted(t, model.StateApplied, "fog", "1.flac")
	for range 2 {
		w.count(t)
		onPage(t, w.page(t, "/papierkorb"), []string{maybe}, []string{"Hier erscheint", `href="/verlauf/1"`})
	}
	w.put(t, "fog/1.flac")
	w.count(t)
	onPage(t, w.page(t, "/papierkorb"), []string{`href="/verlauf/1"`, undoOne}, []string{maybe})
}

// A change applied while it was counted as running is not taken for emptied.
func TestTrashRanWhileCounted(t *testing.T) {
	w := newTrashWorld(t)
	id := w.deleted(t, model.StateRunning, "fog", "1.flac")
	w.put(t, "other")
	w.count(t)
	onPage(t, w.page(t, "/papierkorb"), []string{`href="/verlauf/1"`, "läuft"}, []string{undoOne})

	w.put(t, "fog/1.flac")
	if err := w.log.SetState(id, model.StateApplied, ""); err != nil {
		t.Fatal(err)
	}
	onPage(t, w.page(t, "/papierkorb"), []string{`href="/verlauf/1"`, "wird gezählt"}, nil)
}

// A row with a file gone says so and offers no way back.
func TestTrashHalf(t *testing.T) {
	w := newTrashWorld(t)
	w.deleted(t, model.StateApplied, "fog", "1.flac", "2.flac")
	w.put(t, "fog/1.flac")
	w.count(t)
	onPage(t, w.page(t, "/papierkorb"), []string{"1 von 2 Dateien", "Zurücklegen geht nicht mehr"}, []string{undoOne, "bringt den Ordner"})
}

// A folder of the trash that may not be read is named; the rest is counted, and
// its changes are not taken for emptied.
func TestTrashShutFolder(t *testing.T) {
	w := newTrashWorld(t)
	w.deleted(t, model.StateApplied, "fog", "1.flac")
	w.deleted(t, model.StateApplied, "rain", "1.flac")
	w.put(t, "fog/1.flac", "rain/1.flac")
	shut := filepath.Join(w.folders[model.RootTrash], "fog")
	if err := os.Chmod(shut, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(shut, 0o755) })
	w.count(t)
	onPage(t, w.page(t, "/papierkorb"), []string{"Nicht gelesen", "<code>fog</code>", `href="/verlauf/1"`, "nicht gezählt", `action="/verlauf/2/zuruecknehmen"`}, []string{"Konnte nicht gezählt werden"})
}

// What has no row of its own is not said to be of no change.
func TestTrashLoose(t *testing.T) {
	w := newTrashWorld(t)
	w.deleted(t, model.StateFailed, "fog", "1.flac")
	w.put(t, "fog/1.flac")
	w.count(t)
	onPage(t, w.page(t, "/papierkorb"), []string{"Ohne eigene Zeile", "Kontor selbst zurückgenommen", "Sicherung"}, []string{"zuzuordnen"})
}

// A page beyond the last is the last, and the time of the count shows.
func TestTrashBeyond(t *testing.T) {
	w := newTrashWorld(t)
	for i := range 51 {
		name := strconv.Itoa(i)
		w.deleted(t, model.StateApplied, name, "1.flac")
		w.put(t, name+"/1.flac")
	}
	w.count(t)
	onPage(t, w.page(t, "/papierkorb?seite=999"), []string{`href="/verlauf/1"`, "seite=1", "Gezählt"}, []string{"Hier erscheint"})
}

// undoing stores an undo of change id in this state.
func (w trashWorld) undoing(t *testing.T, id int64, state model.ChangeState) int64 {
	t.Helper()
	undo, err := w.log.Add(model.Change{Kind: model.ChangeUndo, State: state, Undoes: id, Title: "fog", Folder: "auto/fog", Created: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	return undo
}

// While its undo is not over, a change still needs what is in the trash.
func TestTrashUndoing(t *testing.T) {
	for state, told := range map[model.ChangeState]string{model.StateRunning: "läuft", model.StateReverting: "wird zurückgenommen", model.StateStuck: "hängt"} {
		t.Run(string(state), func(t *testing.T) {
			w := newTrashWorld(t)
			w.undoing(t, w.deleted(t, model.StateApplied, "fog", "1.flac", "2.flac"), state)
			w.put(t, "fog/1.flac")
			w.count(t)
			onPage(t, w.page(t, "/papierkorb"), []string{`href="/verlauf/1"`, "Rückgängig offen (" + told + ")", "nicht löschen", `href="/verlauf/2"`},
				[]string{"1 von 2", "Zurücklegen geht nicht mehr", undoOne})
		})
	}
}

// Counted while its undo had the files, a change is not gone once that went back.
func TestTrashUndoWentBack(t *testing.T) {
	w := newTrashWorld(t)
	undo := w.undoing(t, w.deleted(t, model.StateApplied, "fog", "1.flac"), model.StateRunning)
	w.put(t, "other")
	w.count(t)
	w.put(t, "fog/1.flac")
	if err := w.log.SetState(undo, model.StateFailed, ""); err != nil {
		t.Fatal(err)
	}
	onPage(t, w.page(t, "/papierkorb"), []string{`href="/verlauf/1"`, "wird gezählt"}, nil)
}

// What Kontor took out again itself is no sign of a missing drive.
func TestTrashPutBackByKontor(t *testing.T) {
	w := newTrashWorld(t)
	id := w.deleted(t, model.StateApplied, "fog", "1.flac")
	w.put(t, "fog/1.flac")
	w.count(t)
	if err := os.RemoveAll(filepath.Join(w.folders[model.RootTrash], "fog")); err != nil {
		t.Fatal(err)
	}
	if err := w.log.SetState(id, model.StateUndone, ""); err != nil {
		t.Fatal(err)
	}
	w.count(t)
	onPage(t, w.page(t, "/papierkorb"), []string{"Hier erscheint"}, []string{"nicht eingehängt"})
}

// A folder that held only loose files is missed too.
func TestTrashNoFolderLoose(t *testing.T) {
	w := newTrashWorld(t)
	w.put(t, "stray")
	w.count(t)
	if err := os.RemoveAll(w.folders[model.RootTrash]); err != nil {
		t.Fatal(err)
	}
	w.count(t)
	onPage(t, w.page(t, "/papierkorb"), []string{"Ordner fehlt"}, nil)
}

// An interrupted change is called so.
func TestTrashInterrupted(t *testing.T) {
	w := newTrashWorld(t)
	w.deleted(t, model.StateRunning, "fog", "1.flac")
	if err := w.log.NoteCut(func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	w.count(t)
	onPage(t, w.page(t, "/papierkorb"), []string{"Offen (unterbrochen)"}, []string{"Offen (läuft)"})
}

const (
	speedEmptied = 20000 // changes, all but the newest speedHeld emptied by hand
	speedHeld    = 100
	speedMoved   = 30 // files of each
)

// A page of a long history whose trash is mostly emptied answers within the
// budget, before the first count and after it.
func TestSpeedTrash(t *testing.T) {
	skipRaced(t)

	w := newTrashWorld(t)
	for _, query := range []string{
		`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?1)
		 INSERT INTO changes (id, kind, title, folder, state, created) SELECT i, 'shelve', 'A' || i, 'auto/' || i, 'applied', 1766000000 FROM n WHERE ?2 > 0`,
		`WITH RECURSIVE n(i) AS (SELECT 0 UNION ALL SELECT i + 1 FROM n WHERE i < ?2 - 1)
		 INSERT INTO steps (change_id, seq, kind, from_root, from_rel, to_root, to_rel, from_sum, before, after)
		 SELECT c.id, i, 'move', 'inbox', c.folder || '/' || i || '.flac', 'trash', c.id || '/' || i || '.flac', '', 'null', 'null' FROM changes c, n WHERE c.id <= ?1`,
	} {
		if _, err := w.db.Exec(query, speedEmptied, speedMoved); err != nil {
			t.Fatal(err)
		}
	}
	for i := range speedHeld {
		w.put(t, strconv.Itoa(speedEmptied-i)+"/0.flac")
	}

	timed(t, w.server, "/papierkorb")
	w.count(t)
	for _, path := range []string{"/papierkorb", "/papierkorb?seite=2", "/papierkorb?grund=deleted"} {
		timed(t, w.server, path)
	}
}
