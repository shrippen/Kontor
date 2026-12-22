package inbox

import (
	"errors"
	"fmt"
	"path/filepath"
	"testing"

	"kontor/internal/db"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/testkit"
)

// shelver is a service that takes asks but serves none.
func shelver(t *testing.T, folders ...string) *Service {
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
	s := New(testkit.Folders(t), nil, nil, nil, matches, Rules{})
	s.writing.Store(true)
	return s
}

// Of many folders only those that can be moved are queued: not an unknown
// one, one with a preview that waits, one in the lane already, none
// twice; the others are counted as skipped.
func TestAskMovesSkips(t *testing.T) {
	s := shelver(t, "preview/a", "preview/b", "bootleg/c")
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
	s := shelver(t, "preview/a")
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
	s := shelver(t, folders...)

	taken, skipped, err := s.AskTrash(folders)
	if err != nil || taken != askQueue || skipped != 3 {
		t.Errorf("taken %d, skipped %d, %v, want %d, 3, nil", taken, skipped, err, askQueue)
	}
}
