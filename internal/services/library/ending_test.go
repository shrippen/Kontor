package library_test

import (
	"errors"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// wrong lays an album with one FLAC called ".mp3" and its lyrics into the
// library and reads it.
func wrong(t *testing.T, w world) {
	t.Helper()
	tags := model.Tags{"ALBUM": {"Fog"}, "ALBUMARTIST": {"Ann"}, "TITLE": {"One"}}
	w.audio(t, editFolder+"/1.flac", tags)
	if err := errors.Join(os.Rename(w.path(editFolder+"/1.flac"), w.path(editFolder+"/1.mp3")),
		os.WriteFile(w.path(editFolder+"/1.lrc"), []byte("words"), 0o644)); err != nil {
		t.Fatal(err)
	}
	w.scan(t, library.Result{Albums: 1, Read: 1})
}

// renaming waits until the job of the page is over.
func renaming(t *testing.T, w world) library.Ending {
	t.Helper()
	for deadline := time.Now().Add(editWait); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		ending, err := w.library.Ending(editFolder)
		if err != nil {
			t.Fatal(err)
		}
		if !ending.Waiting {
			return ending
		}
	}
	t.Fatal("timed out")
	return library.Ending{}
}

func (w world) endingHints(t *testing.T) (out []model.Misnamed) {
	t.Helper()
	hints, err := w.library.Hints()
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range hints {
		if h.Kind == model.HintEnding {
			out = append(out, h.Misnamed...)
		}
	}
	return out
}

// renamed checks that the track alone got another name.
func (w world) renamed(t *testing.T, before map[string]string) {
	t.Helper()
	want := maps.Clone(before)
	want[w.path(editFolder+"/1.flac")] = want[w.path(editFolder+"/1.mp3")]
	delete(want, w.path(editFolder+"/1.mp3"))
	if got := testkit.Tree(t, w.folders[model.RootLibrary]); !maps.Equal(got, want) {
		t.Errorf("after: %v", got)
	}
}

// The hint names the file; correcting renames it, and only it.
func TestCorrectEnding(t *testing.T) {
	w := editable(t)
	wrong(t, w)
	want := []model.Misnamed{{File: "1.mp3", Format: model.FormatFLAC}}
	if got := w.endingHints(t); !slices.Equal(got, want) {
		t.Fatalf("hints %v", got)
	}
	if entry, err := w.albums.Entry(editFolder); err != nil || entry.Tracks[0].Title != "One" {
		t.Errorf("read by its name: %+v %v", entry.Tracks, err)
	}
	before := testkit.Tree(t, w.folders[model.RootLibrary])

	if err := w.library.AskRename(editFolder); err != nil {
		t.Fatal(err)
	}
	ending := renaming(t, w)
	if ending.Planned == 0 || len(ending.Steps) != 1 || ending.Cue {
		t.Fatalf("preview: %+v %v", ending, ending.Failed)
	}
	if got := testkit.Tree(t, w.folders[model.RootLibrary]); !maps.Equal(got, before) {
		t.Fatal("the preview changed files")
	}

	if err := w.library.AskRenameWrite(editFolder, ending.Planned); err != nil {
		t.Fatal(err)
	}
	renaming(t, w)
	w.renamed(t, before)
	if hints := w.endingHints(t); len(hints) != 0 {
		t.Errorf("still hinted: %v", hints)
	}

	if _, err := w.changes.Undo(ending.Planned); err != nil {
		t.Fatal(err)
	}
	if got := testkit.Tree(t, w.folders[model.RootLibrary]); !maps.Equal(got, before) {
		t.Errorf("after undo: %v", got)
	}
}

// A name that is there, also in another spelling, is named and nothing renamed.
func TestCorrectEndingTaken(t *testing.T) {
	w := editable(t)
	wrong(t, w)
	if err := os.WriteFile(w.path(editFolder+"/1.FLAC"), []byte("other"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := testkit.Tree(t, w.folders[model.RootLibrary])
	if err := w.library.AskRename(editFolder); err != nil {
		t.Fatal(err)
	}
	ending := renaming(t, w)
	taken := new(library.NameTaken)
	if !errors.As(ending.Failed, &taken) || taken.Name != "1.flac" || ending.Planned != 0 {
		t.Errorf("%+v %v", ending, ending.Failed)
	}
	if got := testkit.Tree(t, w.folders[model.RootLibrary]); !maps.Equal(got, before) {
		t.Error("files changed")
	}
}

// The preview tells of a cue sheet; while read-only nothing is asked for.
func TestCorrectEndingCueAndOff(t *testing.T) {
	w := newWorld(t)
	wrong(t, w)
	if err := os.WriteFile(w.path(editFolder+"/album.CUE"), []byte(`FILE "1.mp3"`), 0o644); err != nil {
		t.Fatal(err)
	}
	w.scan(t, library.Result{Albums: 1, Read: 1})
	ending, err := w.library.Ending(editFolder)
	if err != nil || !ending.Cue || ending.Can {
		t.Errorf("%+v %v", ending, err)
	}
	if err := w.library.AskRename(editFolder); !errors.Is(err, library.ErrReadOnly) {
		t.Errorf("preview while read-only: %v", err)
	}
	if err := w.library.AskRenameWrite(editFolder, 1); !errors.Is(err, library.ErrReadOnly) {
		t.Errorf("write while read-only: %v", err)
	}
}

// A name of 255 bytes is read; corrected it would be too long, and the preview
// says so.
func TestCorrectEndingLong(t *testing.T) {
	w := editable(t)
	name := strings.Repeat("a", 251) + ".mp3"
	w.audio(t, editFolder+"/1.flac", model.Tags{"ALBUM": {"Fog"}, "TITLE": {"One"}})
	if err := os.Rename(w.path(editFolder+"/1.flac"), w.path(editFolder+"/"+name)); err != nil {
		t.Fatal(err)
	}
	w.scan(t, library.Result{Albums: 1, Read: 1})
	if entry, err := w.albums.Entry(editFolder); err != nil || entry.Tracks[0].Title != "One" {
		t.Fatalf("%+v %v", entry.Tracks, err)
	}

	if err := w.library.AskRename(editFolder); err != nil {
		t.Fatal(err)
	}
	ending := renaming(t, w)
	long := new(library.NameLong)
	if !errors.As(ending.Failed, &long) || long.Name != name || ending.Planned != 0 {
		t.Errorf("%d %v", ending.Planned, ending.Failed)
	}
}

// The albums marked by the migration are read by the next scan, once.
func TestScanReread(t *testing.T) {
	w := newWorld(t)
	w.audio(t, "Ann/Fog/1.flac", model.Tags{"ALBUM": {"Fog"}})
	w.scan(t, library.Result{Albums: 1, Read: 1})
	w.scan(t, library.Result{Albums: 1})
	if _, err := w.db.Exec("INSERT INTO reread SELECT folder FROM albums"); err != nil {
		t.Fatal(err)
	}
	w.scan(t, library.Result{Albums: 1, Read: 1})
	w.scan(t, library.Result{Albums: 1})
}

// A new cover takes the embedded pictures out; a misnamed track, hidden or
// not, keeps its own and does not hold the cover up.
func TestCoverBesideMisnamed(t *testing.T) {
	for name, tail := range map[string][]byte{"renamable": nil, "hidden": append([]byte("TAGOld"), make([]byte, 122)...)} {
		w := editable(t)
		w.library.UsePictures(library.Pictures{Offers: repos.NewOffers(w.db), Looks: jobs.New(), Tidy: true})
		tags := model.Tags{"ALBUM": {"Fog"}, "ALBUMARTIST": {"Ann"}, "TITLE": {"One"}}
		ext := ".flac"
		if tail != nil {
			ext = ".m4a"
		}
		w.audio(t, editFolder+"/1.flac", tags)
		w.audio(t, editFolder+"/2"+ext, tags)
		testkit.Pictures(t, w.path(editFolder+"/1.flac"), 1)
		testkit.Pictures(t, w.path(editFolder+"/2"+ext), 1)
		data, err := os.ReadFile(w.path(editFolder + "/2" + ext))
		if err != nil {
			t.Fatal(err)
		}
		if err := errors.Join(os.Remove(w.path(editFolder+"/2"+ext)),
			os.WriteFile(w.path(editFolder+"/2.mp3"), append(data, tail...), 0o644)); err != nil {
			t.Fatal(err)
		}
		w.scan(t, library.Result{Albums: 1, Read: 1})

		owner := library.AlbumOwner(editFolder)
		if err := w.library.Upload(owner, testkit.Cover(t)); err != nil {
			t.Fatal(err)
		}
		if err := w.library.AskCover(editFolder, library.Wish{Cover: model.ContentSum(string(testkit.Cover(t)))}); err != nil {
			t.Fatal(err)
		}
		covers := covered(t, w)
		if covers.Failed != nil || covers.Planned == nil || covers.Planned.Tracks != 1 || len(covers.Planned.New) != 1 {
			t.Errorf("%s: %+v %v", name, covers.Planned, covers.Failed)
		}
	}
}

// covered waits until the preview of the cover is made or refused.
func covered(t *testing.T, w world) library.Covers {
	t.Helper()
	for deadline := time.Now().Add(editWait); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		covers, err := w.library.Covers(editFolder)
		if err != nil {
			t.Fatal(err)
		}
		if !covers.Writing {
			return covers
		}
	}
	t.Fatal("timed out")
	return library.Covers{}
}

// The mark of a track without singing hangs on its name: it goes with the new
// one, and back (L-05).
func TestCorrectEndingKeepsMark(t *testing.T) {
	w := editable(t)
	wrong(t, w)
	marks := repos.NewLyrics(w.db)
	if err := marks.SetMarks(editFolder, []string{"1.mp3"}, model.Instrumental); err != nil {
		t.Fatal(err)
	}
	marked := func(want string) {
		t.Helper()
		got, err := marks.Marks(editFolder)
		if err != nil || !maps.Equal(got, map[string]bool{want: true}) {
			t.Errorf("marks %v %v, want %s", got, err, want)
		}
	}

	if err := w.library.AskRename(editFolder); err != nil {
		t.Fatal(err)
	}
	planned := renaming(t, w).Planned
	if err := w.library.AskRenameWrite(editFolder, planned); err != nil {
		t.Fatal(err)
	}
	renaming(t, w)
	marked("1.flac")

	if _, err := w.changes.Undo(planned); err != nil {
		t.Fatal(err)
	}
	marked("1.mp3")
}
