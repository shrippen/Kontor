package bookcare

import (
	"errors"
	"os"
	"testing"

	"kontor/internal/model"
	"kontor/internal/services/books"
	"kontor/internal/testkit"
)

// A book left out at the click is looked at again after a restart.
func TestFixRunKeepsLeftOut(t *testing.T) {
	w := newIntake(t)
	for _, title := range []string{"A", "B"} {
		testkit.Audio(t, w.annPath(title+"/a.m4b"), model.Tags{"ALBUM": {title}, "ARTIST": {"Ann"}})
		write(t, w.annPath(title+"/desc.txt"), "M\xfcller")
	}
	w.rescan(t)

	_, fixes := w.keeping(t)
	w.rescan(t)
	unbegun(t, fixes, func() error {
		picks := w.picks(t)
		w.tended[novels].partial = func() bool { return true }
		return w.AskTexts(novels, picks)
	})
	if now, err := w.Fixing(novels); err != nil || len(now.Skipped) != 2 || now.Total != 2 {
		t.Fatalf("at the click: %+v %v", now, err)
	}

	_, fixes = w.keeping(t)
	w.rescan(t)
	resumed(t, fixes)
	if now, err := w.Fixing(novels); err != nil || now.Done != 2 || now.Total != 2 || len(now.Skipped) != 0 {
		t.Errorf("after the restart: %+v %v", now, err)
	}
}

// Audio that came since the scan may be another book; the shadow files of macOS
// are not audio.
func TestEditBookNewAudio(t *testing.T) {
	w := shelved(t, "a.m4b")
	want := w.wanted(t, books.Edits{books.FieldTitle: "Mist"})
	write(t, w.annPath("Fog/._b.mp3"), "shadow")
	if now := w.previewed(t, want); now.Failed != nil || now.Planned == nil {
		t.Fatalf("shadow file: %+v", now)
	}

	testkit.Audio(t, w.annPath("Fog/CD9/x.mp3"), model.Tags{"ALBUM": {"Another"}})
	want.Fields[books.FieldTitle] = "Haze"
	if now := w.previewed(t, want); !errors.Is(now.Failed, books.ErrChanged) {
		t.Errorf("new audio: %+v", now)
	}
}

// A shadow file of macOS holds up no move and goes along.
func TestMoveBooksShadow(t *testing.T) {
	w, begin := wrong(t, map[string]string{"[A]": "A"})
	picks, _, _ := w.moves(t)
	if err := w.AskFolders(novels, picks); err != nil {
		t.Fatal(err)
	}
	write(t, w.annPath("[A]/._b.mp3"), "shadow")
	begin()
	if got := w.ended(t); got != "1 of 1" {
		t.Error(got)
	}
	if _, err := os.Stat(w.annPath("A/._b.mp3")); err != nil {
		t.Error(err)
	}
}
