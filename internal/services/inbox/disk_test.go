package inbox

import (
	"errors"
	"io"
	"syscall"
	"testing"
	"testing/iotest"

	"kontor/internal/files/apply"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
	"kontor/internal/services/prepare"
	"kontor/internal/testkit"
)

// What the disk refuses an upload for reaches the page as an error of the
// inbox, which still tells the cause.
func TestUploadDisk(t *testing.T) {
	d := testkit.Database(t)
	folders := testkit.Folders(t)
	s := newService(folders, nil, nil, change.New(repos.NewChanges(d), repos.NewMark(d), apply.New(folders, apply.Writable), folders), nil, nil, prepare.Rules{}, jobs.New())
	served(t, s)

	for cause, want := range map[syscall.Errno]error{syscall.ENOSPC: ErrNoRoom, syscall.ENAMETOOLONG: ErrBadName} {
		sent := false
		next := func() (Upload, error) {
			if sent {
				return Upload{}, io.EOF
			}
			sent = true
			return Upload{Path: "01.flac", Data: iotest.ErrReader(cause)}, nil
		}
		if _, err := s.Take(autoLane, "Fog", next); !errors.Is(err, want) || !errors.Is(err, cause) {
			t.Errorf("%v: %v", cause, err)
		}
	}
}
