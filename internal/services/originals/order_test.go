package originals

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/services/books"
)

// A change that ends just as it is asked whether one is at work ends nothing.
func TestCheckChangeEndsBetween(t *testing.T) {
	s, _, _, _, log := twoChecked(t)
	readOriginals(t, s, 2)
	s.UseRescan(func(name string) {
		if _, err := s.Scan(context.Background(), name, atOnce); err != nil {
			t.Error(err)
		}
	})
	id, err := log.Add(model.Change{Kind: model.ChangeMove, Folder: "Ann Lee/Fog", State: model.StateRunning, Created: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	endsWhenAsked(s, log, func() {
		if err := log.SetState(id, model.StateApplied, ""); err != nil {
			t.Error(err)
		}
	})
	ctx, stop := context.WithTimeout(context.Background(), 4*books.FixPause)
	defer stop()
	if _, err := s.awaitRead(ctx); err != nil {
		t.Error(err)
	}
}

// A book that comes while the check runs may leave an original unsure: it is
// named with why, as nothing it was measured against did that.
func TestCheckNewBookMeanwhile(t *testing.T) {
	s, decoder, library, _, _ := twoChecked(t)
	decoder.after = func(string) {
		decoder.after = nil
		noise(t, filepath.Join(library, "Ann Lee/Sea again/Sea.m4b"), "8", "8", "-metadata", "album=Sea")
		if _, err := s.Scan(context.Background(), novels, atOnce); err != nil {
			t.Fatal(err)
		}
	}
	err := s.checkOriginals(context.Background())
	if !errors.Is(err, errMoved) || !strings.Contains(err.Error(), "Sea") || !strings.Contains(err.Error(), string(WhyBooks)) {
		t.Errorf("run: %v", err)
	}
}

// The order for a scan is given once for each count of changes, and ends the
// wait once that scan is over and the library still behind.
func TestCheckOrdersOnce(t *testing.T) {
	cases := map[string]struct {
		read func(t *testing.T, s site) // what becomes of the order
		want error
	}{
		"not read yet": {func(*testing.T, site) {}, context.DeadlineExceeded},
		"read and still behind": {func(t *testing.T, s site) {
			// A scan that is over and has not looked: the change stays unseen.
			if _, err := s.Scan(context.Background(), novels, func(func() error) error { return nil }); err != nil {
				t.Error(err)
			}
		}, errUnsettled},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			s, _, _, _, log := twoChecked(t)
			readOriginals(t, s, 2)
			changed(t, log)
			orders := 0
			s.UseRescan(func(string) {
				orders++
				c.read(t, s)
			})
			ctx, stop := context.WithTimeout(context.Background(), 8*books.FixPause)
			defer stop()
			if _, err := s.awaitRead(ctx); !errors.Is(err, c.want) || orders != 1 {
				t.Errorf("%v, %d orders", err, orders)
			}
		})
	}
}

// Without who reads the libraries there is nothing to wait for.
func TestCheckNobodyReads(t *testing.T) {
	s, _, _, _, log := twoChecked(t)
	readOriginals(t, s, 2)
	changed(t, log)
	s.UseRescan(nil)
	if _, err := s.awaitRead(context.Background()); !errors.Is(err, errUnsettled) {
		t.Error(err)
	}
}

// A change that ends while the ordered scan runs has another one ordered.
func TestCheckOrdersForEachChange(t *testing.T) {
	s, _, _, _, log := twoChecked(t)
	readOriginals(t, s, 2)
	ends := func() {
		if _, err := log.Add(model.Change{Kind: model.ChangeMove, Folder: "Ann Lee/Fog", State: model.StateApplied, Created: time.Now()}); err != nil {
			t.Error(err)
		}
	}
	ends()
	orders := 0
	s.UseRescan(func(name string) {
		orders++
		if _, err := s.Scan(context.Background(), name, atOnce); err != nil {
			t.Error(err)
		}
		if orders == 1 {
			ends()
		}
	})
	ctx, stop := context.WithTimeout(context.Background(), 8*books.FixPause)
	defer stop()
	if _, err := s.awaitRead(ctx); err != nil || orders != 2 {
		t.Errorf("%v, %d orders", err, orders)
	}
}
