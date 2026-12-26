package main

import (
	"context"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/testkit"
)

// The daily backup run forgets uploads whose week is over (C-01).
func TestPicturesExpire(t *testing.T) {
	config(t, testkit.Folders(t), false)
	a := opened(t)
	store := repos.NewOffers(a.db)
	for sum, age := range map[string]time.Duration{"old": 8 * 24 * time.Hour, "new": time.Hour} {
		offer := model.Offer{Sum: sum, Source: model.SourceUpload, Picture: []byte("x"), Thumb: []byte("t")}
		if _, err := store.Add("album:A", offer, time.Now().Add(-age)); err != nil {
			t.Fatal(err)
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); a.backup(ctx) }()
	waitFor(t, "the old upload to go", func() bool {
		offers, err := store.List("album:A")
		return err == nil && len(offers) == 1 && offers[0].Sum == "new"
	})
	cancel()
	<-done
}
