package change

import (
	"errors"
	"testing"

	"kontor/internal/files/apply"
)

// The answer of the library is kept; another writer and the switch say nothing of it.
func TestKnown(t *testing.T) {
	s := &Service{}
	if got := s.Known(); got.Asked {
		t.Fatalf("asked at the start: %+v", got)
	}
	gone := errors.New("the disk is gone")
	s.keep(gone)
	s.keep(ErrBusy)
	s.keep(apply.ErrReadOnly)
	if got := s.Known(); !got.Asked || got.Err != gone {
		t.Errorf("refused: %+v", got)
	}
	s.keep(nil)
	if got := s.Known(); !got.Asked || got.Err != nil {
		t.Errorf("writable again: %+v", got)
	}
}
