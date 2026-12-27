package web

import (
	"errors"
	"testing"

	"kontor/internal/services/inbox"
)

// A preview the page offers no button for is refused at once: a script would
// not learn that the job did nothing.
func TestConfirmable(t *testing.T) {
	for name, c := range map[string]struct {
		found inbox.Result
		want  error
	}{
		"fine":              {inbox.Result{}, nil},
		"folder changed":    {inbox.Result{Stale: true}, inbox.ErrNoPlan},
		"library held":      {inbox.Result{Blocked: inbox.BlockHeld}, errHeld},
		"library unchecked": {inbox.Result{Blocked: inbox.BlockUnchecked}, errHeld},
	} {
		if got := confirmable(c.found); !errors.Is(got, c.want) {
			t.Errorf("%s: %v", name, got)
		}
	}
}
