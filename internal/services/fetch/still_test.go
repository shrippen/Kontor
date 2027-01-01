package fetch_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/services/fetch"
)

// Work on the folders of the plugins waits for the download under way and lets
// no other begin; then the downloads go on.
func TestStill(t *testing.T) {
	r := newRig(t, "one")
	r.write("one", "wait", "")
	r.start("", fetch.Fetching)
	r.queue()
	r.loading()

	short, stop := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer stop()
	if err := r.s.Still(short, func() error { t.Error("worked beside a download"); return nil }); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("while one runs: %v", err)
	}

	worked, failed := make(chan error, 1), errors.New("failed")
	go func() { worked <- r.s.Still(context.Background(), func() error { return failed }) }()
	time.Sleep(300 * time.Millisecond) // until it waits
	_, err := r.s.Queue("Bob", "Sea", "")
	check(t, err)
	r.remove("one", "wait")
	if err := <-worked; !errors.Is(err, failed) {
		t.Errorf("the error of the work: %v", err)
	}
	r.until("both ended", func(v fetch.View) bool {
		for _, item := range v.Queue {
			if item.State == model.DownloadWaiting || item.State == model.DownloadRunning {
				return false
			}
		}
		return len(v.Queue) == 0
	})
}
