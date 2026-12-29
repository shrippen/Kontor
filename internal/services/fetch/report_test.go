package fetch

import (
	"fmt"
	"testing"

	"kontor/internal/services/change"
)

// An address with a key hides what of an error is foreign; that the inbox is
// away is Kontor's own word (#395).
func TestStoredInboxAway(t *testing.T) {
	got := stored(fmt.Errorf("/staging/1: %w", change.ErrInbox), "https://example.org/a?token=hunter2token")
	if got != change.ErrInbox.Error() {
		t.Errorf("%q", got)
	}
}
