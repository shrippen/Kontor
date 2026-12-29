package fetch_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/services/fetch"
)

// A download into the empty mount point of the inbox is held, with nothing
// written there, and goes on once the disk is back (#395).
func TestInboxAwayHolds(t *testing.T) {
	r := newRig(t, "one")
	r.start("", fetch.Fetching)
	inbox := r.folders[model.RootInbox]
	away := filepath.Join(t.TempDir(), "disk")
	check(t, os.WriteFile(filepath.Join(inbox, scan.InboxMarkName), []byte("mine\n"), 0o644))
	_, err := r.db.Exec("INSERT OR REPLACE INTO meta (name, value) VALUES ('inbox', 'mine')")
	check(t, err)
	check(t, errors.Join(os.Rename(inbox, away), os.Mkdir(inbox, 0o755)))

	r.queue()
	held := r.ended(model.DownloadHeld)
	if left, err := os.ReadDir(inbox); err != nil || len(left) != 0 {
		t.Errorf("written: %v %v", left, err)
	}

	check(t, errors.Join(os.Remove(inbox), os.Rename(away, inbox)))
	check(t, r.s.Hand(held.ID))
	r.ended(model.DownloadDone)
	if !there(r.inbox("Ann - Fog", "01.flac")) {
		t.Error("not in the inbox")
	}
}
