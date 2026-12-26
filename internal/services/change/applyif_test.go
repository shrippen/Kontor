package change_test

import (
	"errors"
	"testing"

	"kontor/internal/model"
	"kontor/internal/testkit"
)

// A change that ApplyIf refused is gone: applying its number by hand would
// pass by what the caller looked at.
func TestApplyIfRefused(t *testing.T) {
	refused := errors.New("the tags changed")
	for name, still := range map[string]func() error{
		"by the check":    func() error { return refused },
		"after the check": func() error { return nil },
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			s := w.good()
			planned := w.planned(t, ".flac")
			if name == "after the check" {
				testkit.Audio(t, w.path(planned.Steps[0].From), model.Tags{"ALBUM": {"edited after the preview"}})
			}

			if err := s.ApplyIf(planned.ID, still); err == nil {
				t.Fatal("applied")
			}
			if err := s.Apply(planned.ID); err == nil {
				t.Error("applied by hand afterwards")
			}
		})
	}
}
