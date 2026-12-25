package change_test

import (
	"errors"
	"os"
	"testing"

	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/services/change"
	"kontor/internal/testkit"
)

// pipingWriter puts a pipe in the place of a file before its first step.
type pipingWriter struct {
	*apply.Writer
	at func()
}

func (p *pipingWriter) Do(step model.Step) error {
	if p.at != nil {
		p.at()
		p.at = nil
	}
	return p.Writer.Do(step)
}

// A pipe that takes the place of a file while a change runs ends it as another
// file there would: failed, all else back.
func TestPipeWhileApplying(t *testing.T) {
	w := newWorld(t)
	testkit.Album(t, w.folders, shelfFolder, ".flac", tracks)
	planned := w.plannedShelve(t, targets()["trash"])
	lost := w.path(planned.Steps[2].From)
	piping := &pipingWriter{Writer: apply.New(w.folders, apply.Writable), at: func() {
		if err := os.Remove(lost); err != nil {
			t.Fatal(err)
		}
		testkit.Pipe(t, lost)
	}}

	testkit.Within(t, func() {
		if err := w.service(piping).Apply(planned.ID); !errors.Is(err, change.ErrChanged) {
			t.Errorf("got %v", err)
		}
	})
	if state := w.state(t, planned.ID); state != model.StateFailed {
		t.Errorf("state %s", state)
	}
	for _, step := range planned.Steps {
		if _, err := os.Lstat(w.path(step.From)); err != nil {
			t.Errorf("not back: %v", err)
		}
	}
}
