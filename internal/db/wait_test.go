package db

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"
)

// A cheap disk stalls for longer than 5 s, with the lock of the writer held by whoever waits
// for it. The others wait too: a check of the night that gives up is not tried again (#428).
func TestWriteWaitsOut(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	const stall = 6 * time.Second
	held, done := make(chan bool), make(chan error, 1)
	go func() {
		done <- Tx(d, func(*sql.Tx) error {
			close(held)
			time.Sleep(stall)
			return nil
		})
	}()
	<-held

	if _, err := d.Exec("INSERT INTO meta (name, value) VALUES ('waited', '1')"); err != nil {
		t.Errorf("gave up: %v", err)
	}
	if err := <-done; err != nil {
		t.Error(err)
	}
}
