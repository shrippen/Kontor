package library_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"kontor/internal/model"
)

// misplaced are the albums the maintenance says belong elsewhere, and why.
func misplaced(t *testing.T, w world) []string {
	t.Helper()
	hints, err := w.library.Hints()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, h := range hints {
		if h.Kind == model.HintFolder || h.Kind == model.HintRule || h.Kind == model.HintCase {
			out = append(out, fmt.Sprint(h.Kind, " ", h.Card.Folder))
		}
	}
	slices.Sort(out)
	return out
}

// A changed title shows at once where the album belongs now.
func TestMisplacedAfterEdit(t *testing.T) {
	w := editing(t)
	want := w.untouched(t)
	want.Album["ALBUM"] = "Mist"
	if err := w.library.AskEdit(editFolder, want); err != nil {
		t.Fatal(err)
	}
	if err := w.library.AskWrite(editFolder, w.settled(t).Planned); err != nil {
		t.Fatal(err)
	}
	if done := w.settled(t); done.Failed != nil {
		t.Fatal(done.Failed)
	}

	misplaced(t, w)
	wanted, err := w.albums.Wanted()
	if err != nil || !strings.HasSuffix(wanted[editFolder].Path, "] Mist") {
		t.Errorf("after the edit: %+v %v", wanted, err)
	}
}
