package inbox

import (
	"context"
	"errors"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/paths"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
	"kontor/internal/services/prepare"
	"kontor/internal/settings"
	"kontor/internal/testkit"
)

// later is another release of the name of ferry, a year younger.
const later = "22222222-2222-3333-4444-555555555555"

// namesakeWorld has inbox folders that are ferry and a later release of
// its name, under rules with %aunique.
func namesakeWorld(t *testing.T) *waitWorld {
	t.Helper()
	w := newWait(t)
	data, err := os.ReadFile("../../wrkit/testdata/enhanced.json")
	must(t, err)
	other := strings.NewReplacer(ferry, later, "2018-05-04", "2019-05-04").Replace(string(data))
	w.answers = map[string]string{"/release/" + ferry: string(data), "/release/" + later: other}

	rules, err := paths.New(settings.Paths{Rules: []settings.PathRule{{Path: "$albumartist/$album%aunique{}/$title"}}})
	must(t, err)
	prepRules := w.rules
	prepRules.Paths = rules
	prep := prepare.New(w.folders, testkit.Unpaced(w.mbClient), nil, w.changes, repos.NewAlbums(w.db), prepRules)
	w.Service = New(prep, w.folders, w.changes, w.matches, repos.NewAlbums(w.db), prepRules, jobs.New())
	must(t, change.Libraries{model.MusicLibrary: w.changes}.Adopt(model.MusicLibrary))

	for _, folder := range []string{"preview/One", "preview/Two"} {
		for i, title := range []string{"Harbour", "Open Sea"} {
			testkit.Audio(t, filepath.Join(w.folders[model.RootInbox], folder, title+".flac"),
				model.Tags{"TITLE": {title}, "TRACKNUMBER": {string(rune('1' + i))}, "COMMENT": {folder}})
		}
	}
	return w
}

// planned is the folder of the library an import of folder as release would take.
func (w *waitWorld) planFor(t *testing.T, folder, release string) model.Change {
	t.Helper()
	p, err := w.Preview(context.Background(), folder, release, model.OriginOwner)
	must(t, err)
	return p.Change
}

// inLibrary puts an album of these tags into the catalogue.
func (w *waitWorld) inLibrary(t *testing.T, folder, release string) {
	t.Helper()
	tags := model.Tags{model.TagAlbumArtist: {"Test Duo"}, model.TagAlbum: {"Night Ferry"}, model.TagDate: {"2017"}, model.TagReleaseType: {"album"}, model.TagReleaseID: {release}}
	track := model.TrackRow{Track: model.Track{Tags: tags}, Name: "a.flac"}
	must(t, repos.NewAlbums(w.db).Put([]model.Entry{{Album: model.Album{Folder: folder, ReleaseID: release, Artist: "Test Duo", Title: "Night Ferry"}, Tracks: []model.TrackRow{track}}}))
}

// A new album whose folder name another album has gets what tells them
// apart (S-06); the other keeps its name (O-10). What may be the same album
// is not told apart: the owner decides (E-10).
func TestPreviewAunique(t *testing.T) {
	const plain = "Test Duo/Night Ferry"
	for name, c := range map[string]struct {
		folder, release, want string
	}{
		"nothing there":                 {"", "", plain},
		"another release":               {plain, "other", plain + " [2018]"},
		"another, elsewhere":            {"Test Duo/Ferry, old", "other", plain + " [2018]"},
		"the same release":              {plain, ferry, plain},
		"the same release, elsewhere":   {"Test Duo/Ferry, old", ferry, plain},
		"release unknown, same folder":  {plain, "", plain},
		"release unknown, other folder": {"Test Duo/Ferry, old", "", plain + " [2018]"},
	} {
		t.Run(name, func(t *testing.T) {
			w := namesakeWorld(t)
			if c.folder != "" {
				w.inLibrary(t, c.folder, c.release)
			}
			if got := w.planFor(t, "preview/One", ferry).Folder; got != c.want {
				t.Errorf("folder %q, want %q", got, c.want)
			}
		})
	}
}

// Replacing takes the plain name of the album it replaces (E-10).
func TestPreviewAuniqueReplace(t *testing.T) {
	const plain = "Test Duo/Night Ferry"
	w := namesakeWorld(t)
	testkit.Audio(t, filepath.Join(w.folders[model.RootLibrary], plain, "a.flac"), nil)
	w.inLibrary(t, plain, "other")

	p, err := w.prep.PreviewPaired(context.Background(), "preview/One", ferry, model.OriginOwner, prepare.PreviewReplace, plain, nil, nil)
	must(t, err)
	if p.Change.Folder != plain || p.Change.Replaces != plain {
		t.Errorf("folder %q replaces %q", p.Change.Folder, p.Change.Replaces)
	}
}

// Two new albums of one name, one after the other, do not land in one place:
// the second is planned beside the first, and a preview made before the first
// came in is refused.
func TestPreviewAuniqueTwice(t *testing.T) {
	w := namesakeWorld(t)
	first := w.planFor(t, "preview/One", ferry)
	early := w.planFor(t, "preview/Two", later)
	must(t, w.changes.Apply(first.ID))

	if first.Folder != early.Folder {
		t.Fatalf("%q and %q: planned before either came in", first.Folder, early.Folder)
	}
	if err := w.changes.Apply(early.ID); !errors.Is(err, change.ErrTaken) {
		t.Fatalf("the second into the same folder: %v", err)
	}

	second := w.planFor(t, "preview/Two", later)
	if second.Folder == first.Folder || path.Dir(second.Folder) != "Test Duo" || second.Folder != first.Folder+" [2019]" {
		t.Errorf("second %q beside %q", second.Folder, first.Folder)
	}
	must(t, w.changes.Apply(second.ID))
}

// stored asks for the import of the folder's preview and waits for it.
func (w *waitWorld) stored(t *testing.T, folder string, id int64) {
	t.Helper()
	must(t, w.AskStore(folder, id))
	w.idle(t, folder)
}

// The second of two albums of one name, both planned before either came in,
// is refused: the row says in the owner's language that a new preview helps,
// and offers the old one no longer. The new one does.
func TestStoreNamesake(t *testing.T) {
	w := namesakeWorld(t)
	w.rules.Quiet = 0
	w.pass(t, time.Now())
	serve(t, w)

	first := w.planFor(t, "preview/One", ferry)
	early := w.planFor(t, "preview/Two", later)
	w.stored(t, "preview/One", first.ID)
	w.stored(t, "preview/Two", early.ID)

	row := w.rowOf(t, "preview/Two")
	if row.ProblemKey() != "inbox.namesake" || row.Existing != first.Folder {
		t.Fatalf("problem %q, there %q", row.Found.Problem, row.Existing)
	}
	w.unstorable(t, "preview/Two", early.ID)

	second := w.planFor(t, "preview/Two", later)
	w.stored(t, "preview/Two", second.ID)
	if second.Folder == first.Folder || w.row(t, "preview/Two").Folder != "" {
		t.Errorf("second %q, row %+v", second.Folder, w.row(t, "preview/Two"))
	}
}

// auto never meets that: it plans right before it stores, and an album of a
// name the library has waits for the owner (E-10).
func TestAutoNamesake(t *testing.T) {
	w := namesakeWorld(t)
	w.inLibrary(t, "Test Duo/Night Ferry", "other")
	testkit.Audio(t, filepath.Join(w.folders[model.RootInbox], "auto/Ferry/Harbour.flac"), nil)
	f := model.Found{Folder: "auto/Ferry", Albums: []model.Group{{Name: "Night Ferry", Tracks: 1}},
		Candidates: []model.Candidate{{ReleaseID: ferry, Artist: "Test Duo", Title: "Night Ferry"}}}

	must(t, w.importOnce(context.Background(), f, ferry))
	if got := w.row(t, "auto/Ferry").Problem; !strings.HasPrefix(got.Text, errNamed.Error()) {
		t.Errorf("problem %q", got)
	}
}
