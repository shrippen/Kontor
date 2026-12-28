package albumcare_test

import (
	"testing"
	"time"

	"kontor/internal/services/albumcare"
)

// runDone waits for the run over many albums to be that far.
func (w world) runDone(t *testing.T, want albumcare.Stage) albumcare.Many {
	t.Helper()
	for deadline := time.Now().Add(loudWait); ; time.Sleep(time.Millisecond) {
		now := w.library.Many()
		if now.Stage == want {
			return now
		}
		if time.Now().After(deadline) {
			t.Fatalf("stage %q, want %q: %+v", now.Stage, want, now)
		}
	}
}

// Previews of loudness that waited while the albums moved are not written to
// the old places; the run names the albums.
func TestLoudnessAfterMove(t *testing.T) {
	w := loudEditing(t, deaf{}, map[string][]string{"Old/Fog": {"1.flac"}, "Old/Sea": {"1.mp3"}})
	if err := w.library.AskAllLoudness(); err != nil {
		t.Fatal(err)
	}
	w.loudSettled(t)

	if err := w.library.AskMoveAll(); err != nil {
		t.Fatal(err)
	}
	if err := w.library.AskRun(w.runDone(t, albumcare.StagePlanned).ID); err != nil {
		t.Fatal(err)
	}
	if moved := w.runDone(t, albumcare.StageDone); moved.Done != 2 {
		t.Fatalf("moved %+v", moved)
	}

	if err := w.library.AskLoudWrite(); err != nil {
		t.Fatal(err)
	}
	done := w.runDone(t, albumcare.StageDone)
	if done.Done != 0 || len(done.Skipped) != 2 || done.Skipped[0].Folder != "Old/Fog" || done.Skipped[0].Why != "changed" {
		t.Errorf("%+v %v", done, done.Skipped[0].Err)
	}
}
