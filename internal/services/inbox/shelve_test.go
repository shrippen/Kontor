package inbox

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"kontor/internal/db"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/testkit"
)

// shelver is a service that takes asks but serves none.
func shelver(t *testing.T, folders ...string) (*Service, *repos.Changes) {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })

	matches := repos.NewMatches(d)
	for _, folder := range folders {
		if err := matches.Set(model.Found{Folder: folder}); err != nil {
			t.Fatal(err)
		}
	}
	folder := testkit.Folders(t)
	log := repos.NewChanges(d)
	s := New(folder, nil, nil, change.New(log, repos.NewMark(d), nil, folder), matches, repos.NewAlbums(d), Rules{})
	s.writing.Store(true)
	return s, log
}

// Of many folders only those that can be moved are queued: not an unknown
// one, one with a preview that waits, one in the lane already, none
// twice; the others are counted as skipped.
func TestAskMovesSkips(t *testing.T) {
	s, _ := shelver(t, "preview/a", "preview/b", "bootleg/c")
	s.counting("preview/a", +1)

	taken, skipped, err := s.AskMoves([]string{"preview/a", "preview/b", "preview/b", "bootleg/c", "bootleg/gone"}, "bootleg")
	if err != nil || taken != 1 || skipped != 3 {
		t.Errorf("taken %d, skipped %d, %v, want 1, 3, nil", taken, skipped, err)
	}
	if got := len(s.asks); got != 1 {
		t.Errorf("%d asks queued, want 1", got)
	}
	if a := <-s.asks; a.kind != askMove || a.folder != "preview/b" || a.lane != "bootleg" {
		t.Errorf("ask %+v", a)
	}

	// The preview is done: the folder may go.
	s.counting("preview/a", -1)
	if taken, _, err := s.AskTrash([]string{"preview/a"}); err != nil || taken != 1 {
		t.Errorf("trash: taken %d, %v, want 1", taken, err)
	}
}

// Another lane is one of auto, preview and bootleg; nothing is queued
// while the read-only switch is on.
func TestAskMovesRefused(t *testing.T) {
	s, _ := shelver(t, "preview/a")
	for _, lane := range []string{"", "nope", "library", "../trash", "auto/x"} {
		if _, _, err := s.AskMoves([]string{"preview/a"}, lane); !errors.Is(err, ErrNoLane) {
			t.Errorf("lane %q: %v, want ErrNoLane", lane, err)
		}
	}

	s.writing.Store(false)
	if _, _, err := s.AskMoves([]string{"preview/a"}, "auto"); !errors.Is(err, ErrReadOnly) {
		t.Errorf("move: %v, want ErrReadOnly", err)
	}
	if _, _, err := s.AskTrash([]string{"preview/a"}); !errors.Is(err, ErrReadOnly) {
		t.Errorf("trash: %v, want ErrReadOnly", err)
	}
	if got := len(s.asks); got != 0 {
		t.Errorf("%d asks queued", got)
	}
}

// A full queue skips the rest and counts them.
func TestAskTrashFull(t *testing.T) {
	var folders []string
	for i := range askQueue + 3 {
		folders = append(folders, fmt.Sprintf("preview/album %02d", i))
	}
	s, _ := shelver(t, folders...)

	taken, skipped, err := s.AskTrash(folders)
	if err != nil || taken != askQueue || skipped != 3 {
		t.Errorf("taken %d, skipped %d, %v, want %d, 3, nil", taken, skipped, err, askQueue)
	}
}

// Showing a move names target and reason per folder and queues nothing.
func TestShowMoves(t *testing.T) {
	s, _ := shelver(t, "preview/a", "preview/b", "bootleg/c")
	s.counting("preview/b", +1)

	got, err := s.ShowMoves([]string{"preview/a", "preview/b", "bootleg/c", "bootleg/gone"}, "bootleg")
	want := []Shelving{
		{Folder: "preview/a", To: "inbox/bootleg/a"},
		{Folder: "preview/b", To: "inbox/bootleg/b", Skip: skipComputing},
		{Folder: "bootleg/c", To: "inbox/bootleg/c", Skip: skipSameLane},
		{Folder: "bootleg/gone", To: "inbox/bootleg/gone", Skip: skipUnknown},
	}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("got %+v %v, want %+v", got, err, want)
	}
	if trash, err := s.ShowTrash([]string{"preview/a"}); err != nil || len(trash) != 1 || trash[0].To != "" || trash[0].Skip != "" {
		t.Errorf("trash: %+v %v", trash, err)
	}
	if len(s.asks) != 0 {
		t.Errorf("%d asks queued", len(s.asks))
	}
	if _, err := s.ShowMoves([]string{"preview/a"}, "nope"); !errors.Is(err, ErrNoLane) {
		t.Errorf("lane nope: %v", err)
	}
}

// importing makes an import of the folder in the state, as one may stand.
func importing(t *testing.T, log *repos.Changes, folder string, state model.ChangeState) {
	t.Helper()
	step := model.Step{Kind: model.StepCopy, From: model.Place{Root: model.RootInbox, Rel: folder + "/1.flac"}, To: model.Place{Root: model.RootLibrary, Rel: "A/B/1.flac"}}
	if _, err := log.Add(model.Change{Kind: model.ChangeImport, State: state, Folder: "A/B", Created: time.Now(), Steps: []model.Step{step}}); err != nil {
		t.Fatal(err)
	}
}

// The page tells what the database knows: a target lane that has a folder
// of that name is a reason to skip, as is an import that runs when the
// folder is to go to the trash. One that was taken back may be moved.
func TestShowReasons(t *testing.T) {
	s, log := shelver(t, "preview/twin", "bootleg/twin", "auto/busy", "auto/stuck", "auto/done", "auto/back")
	importing(t, log, "auto/busy", model.StateRunning)
	importing(t, log, "auto/stuck", model.StateStuck)
	importing(t, log, "auto/done", model.StateApplied)
	importing(t, log, "auto/back", model.StateUndone)

	skip := func(rows []Shelving, folder string) string {
		for _, row := range rows {
			if row.Folder == folder {
				return row.Skip
			}
		}
		t.Fatalf("%s not shown", folder)
		return ""
	}

	rows, err := s.ShowMoves([]string{"preview/twin", "auto/busy", "auto/stuck", "auto/done", "auto/back"}, "preview")
	if err != nil {
		t.Fatal(err)
	}
	for folder, want := range map[string]string{"preview/twin": skipSameLane, "auto/busy": skipRunning, "auto/stuck": skipRunning, "auto/done": skipImported, "auto/back": ""} {
		if got := skip(rows, folder); got != want {
			t.Errorf("move %s: skip %q, want %q", folder, got, want)
		}
	}

	rows, err = s.ShowMoves([]string{"preview/twin"}, "bootleg")
	if err != nil || skip(rows, "preview/twin") != skipTaken {
		t.Errorf("move onto a folder of the same name: %+v %v, want skip %q", rows, err, skipTaken)
	}

	rows, err = s.ShowTrash([]string{"auto/busy", "auto/stuck", "auto/done", "auto/back"})
	if err != nil {
		t.Fatal(err)
	}
	for folder, want := range map[string]string{"auto/busy": skipRunning, "auto/stuck": skipRunning, "auto/done": "", "auto/back": ""} {
		if got := skip(rows, folder); got != want {
			t.Errorf("trash %s: skip %q, want %q", folder, got, want)
		}
	}
}
