package inbox

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/services/change"
	"kontor/internal/testkit"
)

// Every folder that is Kontor's turn stops being it after enough passes: the
// search goes weekly, the import is made or refused.
func TestWorkingEnds(t *testing.T) {
	w := newWait(t, "preview/New", "prepare/New", "prepare/Moved", "auto/New", "auto/Sure")
	served(t, w.Service)
	start := time.Now().Add(time.Hour)
	pass := func(now time.Time) {
		t.Helper()
		// An empty library that was not adopted refuses the import.
		if err := w.Pass(context.Background(), now, AlsoImport); err != nil && !errors.Is(err, change.ErrNewLibrary) {
			t.Fatal(err)
		}
	}
	working := func() (out []string) {
		t.Helper()
		found, err := w.Results()
		must(t, err)
		for _, r := range found {
			if r.Stage() == model.StageWorking {
				out = append(out, r.Folder)
			}
		}
		return out
	}

	pass(start)
	moved, sure := w.row(t, "prepare/Moved"), w.row(t, "auto/Sure")
	moved.Tries = unsearched
	sure.Candidates = []model.Candidate{{ReleaseID: ferry, Match: 99}}
	must(t, w.matches.Set(moved))
	must(t, w.matches.Set(sure))
	if len(working()) == 0 {
		t.Fatal("nothing to leave")
	}
	for round := 1; round <= 10; round++ {
		pass(start.Add(time.Duration(round) * 8 * 24 * time.Hour))
	}
	if left := working(); len(left) != 0 {
		t.Errorf("still Kontor's turn: %q", left)
	}
}

// A sound nobody could be asked about is asked again each hour, without end: the
// folder does not wait for that.
func TestUnheardIsYours(t *testing.T) {
	w, e := newEars(t)
	served(t, w.Service)
	e.err = errors.New("down")
	testkit.Audio(t, filepath.Join(w.folders[model.RootInbox], "preview/Mute/01.flac"), model.Tags{"ALBUM": {"Fog"}, "ARTIST": {"Ann"}, "TITLE": {"One"}})
	w.pass(t, time.Now().Add(time.Hour))

	found, err := w.Results()
	must(t, err)
	if len(found) != 1 || !found[0].Unheard || found[0].Stage() != model.StageYours {
		t.Errorf("%+v", found)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
