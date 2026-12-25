package main

import (
	"context"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kontor/internal/services/jobs"
	"kontor/internal/testkit"
)

// stillRuns is how long a test watches for what must not happen.
const stillRuns = 300 * time.Millisecond

// held queues a job that does not hear the stop, as a change does not, and
// runs then once release is closed.
func held(t *testing.T, queue *jobs.Queue, release <-chan struct{}, then func() error) (started <-chan struct{}) {
	t.Helper()
	begun := make(chan struct{})
	err := queue.Add(jobs.Job{Kind: "test", Run: func(context.Context) error {
		close(begun)
		<-release
		return then()
	}})
	if err != nil {
		t.Fatal(err)
	}
	return begun
}

// served runs serve of an opened program until ctx ends.
func served(ctx context.Context, a *app) <-chan error {
	done := make(chan error, 1)
	go func() { done <- a.do(ctx, io.Discard, "serve", nil) }()
	return done
}

func opened(t *testing.T) *app {
	t.Helper()
	a, err := open()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.db.Close() })
	return a
}

// A stop waits for what runs on every queue: a change begun is finished, and
// Navidrome is told of it.
func TestServeStopWaitsForWork(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "new album", ".mp3", 2)
	got := withNavidrome(t, folders, false, nil)
	kontor(t, "preview", "new album")
	a := opened(t)

	release := make(chan struct{})
	wrote := t.TempDir()
	queues := map[string]*jobs.Queue{"examples": a.examples, "joins": a.joins, "asks": a.asks, "fixes": a.fixes, "looks": a.looks}
	begun := []<-chan struct{}{held(t, a.queue, release, func() error { return a.changes.Apply(1) })}
	for name, queue := range queues {
		begun = append(begun, held(t, queue, release, func() error {
			return os.WriteFile(filepath.Join(wrote, name), nil, 0o600)
		}))
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := served(ctx, a)
	for _, one := range begun {
		<-one
	}
	cancel()
	select {
	case err := <-done:
		close(release)
		t.Fatalf("serve returned while work ran: %v", err)
	case <-time.After(stillRuns):
	}

	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	for name := range queues {
		if !exists(filepath.Join(wrote, name)) {
			t.Errorf("%s: not over", name)
		}
	}
	got.want(t, "stop", []string{albumTarget})
}

// Work that does not end is left behind after a while, before Docker kills.
func TestServeStopGivesUp(t *testing.T) {
	const docker = 10 * time.Second
	withNavidrome(t, testkit.Folders(t), false, nil)
	a := opened(t)
	release := make(chan struct{})
	defer close(release)
	begun := held(t, a.queue, release, func() error { return nil })
	log := logs(t)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := served(ctx, a)
	<-begun
	cancel()

	select {
	case err := <-done:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(docker):
		t.Fatal("serve did not return")
	}
	if !strings.Contains(log.String(), "work still ran") {
		t.Errorf("log: %s", log)
	}
}

// startsNothing watches for the first things serve does beside the pages.
func startsNothing(t *testing.T, a *app, begun <-chan struct{}) {
	t.Helper()
	select {
	case <-begun:
		t.Error("a job was started")
	case <-time.After(stillRuns):
	}
	if exists(a.backups) {
		t.Error("a backup was started")
	}
}

// A port that is taken ends serve at once, before any work has begun.
func TestServePortTaken(t *testing.T) {
	config(t, testkit.Folders(t), false)
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	settingsText(t, func(text string) string { return text + "\nlisten: " + taken.Addr().String() + "\n" })
	a := opened(t)
	release := make(chan struct{})
	defer close(release)
	begun := held(t, a.queue, release, func() error { return nil })

	select {
	case err := <-served(context.Background(), a):
		if err == nil {
			t.Error("served on a taken port")
		}
	case <-time.After(waitLimit):
		t.Fatal("serve did not return")
	}
	startsNothing(t, a, begun)
}

// Told to stop before it runs, the server begins no work.
func TestServeStoppedBeginsNothing(t *testing.T) {
	config(t, testkit.Folders(t), false)
	settingsText(t, func(text string) string { return text + "\nlisten: 127.0.0.1:0\n" })
	a := opened(t)
	release := make(chan struct{})
	defer close(release)
	begun := held(t, a.queue, release, func() error { return nil })

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := <-served(ctx, a); err != nil {
		t.Fatal(err)
	}
	startsNothing(t, a, begun)
}
