package inbox

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"kontor/internal/files/scan"
	"kontor/internal/model"
)

// A look at an inbox with music in it marks it (#395).
func TestWatchMarksInbox(t *testing.T) {
	w := newWait(t, "auto/Fog")
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() { w.Watch(ctx, OnlySearch); close(stopped) }()
	defer func() { cancel(); <-stopped }()

	mark := filepath.Join(w.folders[model.RootInbox], scan.InboxMarkName)
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(mark); err == nil {
			return
		}
	}
	t.Error("no mark")
}
