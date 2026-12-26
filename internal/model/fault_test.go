package model

import (
	"errors"
	"fmt"
	"testing"
)

// The kind stays with an error that is wrapped, and two of one text differ.
func TestKindOf(t *testing.T) {
	gone := NotFound("no such thing")
	if got := KindOf(fmt.Errorf("asked: %w", gone)); got != KindNotFound {
		t.Errorf("kind %d", got)
	}
	if got := KindOf(errors.New("no such thing")); got != KindNone {
		t.Errorf("kind of an error without one: %d", got)
	}
	if errors.Is(gone, NotFound("no such thing")) {
		t.Error("two errors are one")
	}
}
