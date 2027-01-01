package main

import (
	"context"
	"io"
	"maps"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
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
	go func() { done <- a.serve(ctx) }()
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
	queues := map[string]*jobs.Queue{"examples": a.examples, "joins": a.joins, "asks": a.asks, "fixes": a.fixes, "looks": a.looks, "checks": a.checks, "words": a.words, "sweeps": a.sweeps, "measures": a.measures}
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
	if !strings.Contains(log.String(), "work still ran") || strings.Contains(log.String(), "did not answer in time") {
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

// A port that is taken ends serve at once, before any work has begun: not even
// an interrupted change is finished, as nobody would tell Navidrome.
func TestServePortTaken(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "new album", ".mp3", 2)
	config(t, folders, false)
	kontor(t, "preview", "new album")
	library := testkit.Tree(t, folders[model.RootLibrary])
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	settingsText(t, func(text string) string { return text + "\nlisten: " + taken.Addr().String() + "\n" })
	a := opened(t)
	interrupted(t, a, 1)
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
	if got := testkit.Tree(t, folders[model.RootLibrary]); !maps.Equal(got, library) {
		t.Error("the interrupted change was finished")
	}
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

// interrupted marks a change as one a crash cut short before its first step.
func interrupted(t *testing.T, a *app, id int64) {
	t.Helper()
	if err := repos.NewChanges(a.db).SetState(id, model.StateRunning, ""); err != nil {
		t.Fatal(err)
	}
}

// listensFree puts a free port into the settings and returns its address.
func listensFree(t *testing.T) string {
	t.Helper()
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := free.Addr().String()
	free.Close()
	settingsText(t, func(text string) string {
		return strings.ReplaceAll(text, "\nlisten: 127.0.0.1:0", "") + "\nlisten: " + address + "\n"
	})
	return address
}

// openRequest leaves the server waiting for the rest of a form.
func openRequest(t *testing.T, address string) {
	t.Helper()
	var conn net.Conn
	waitFor(t, "the server", func() bool {
		var err error
		conn, err = net.Dial("tcp", address)
		return err == nil
	})
	t.Cleanup(func() { conn.Close() })
	_, err := io.WriteString(conn, "POST /login HTTP/1.1\r\nHost: kontor\r\n"+
		"Content-Type: application/x-www-form-urlencoded\r\nContent-Length: 100\r\n\r\npassword=")
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(stillRuns) // until the server reads it
}

// A request that stays open is cut off: no error, and nothing is said of work.
func TestServeStopOpenRequest(t *testing.T) {
	config(t, testkit.Folders(t), false)
	address := listensFree(t)
	a := opened(t)
	log := logs(t)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := served(ctx, a)
	openRequest(t, address)
	cancel()

	begun := time.Now()
	if err := <-done; err != nil {
		t.Error(err)
	}
	// The pages leave time to the work beside them.
	if took := time.Since(begun); took > 5*time.Second {
		t.Errorf("took %v", took)
	}
	if strings.Contains(log.String(), "work still ran") {
		t.Errorf("log: %s", log)
	}
}

// running says whether a process still does; a zombie does not.
func running(pid int) bool {
	stat, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	return err == nil && !strings.Contains(string(stat), ") Z ")
}

// pidOf waits for the number a script writes down.
func pidOf(t *testing.T, file string) (pid int) {
	t.Helper()
	waitFor(t, file, func() bool {
		text, err := os.ReadFile(file)
		if err != nil {
			return false
		}
		pid, err = strconv.Atoi(strings.TrimSpace(string(text)))
		return err == nil
	})
	t.Cleanup(func() {
		if running(pid) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	})
	return pid
}

// A plugin that ignores SIGTERM, and what it started, are gone when serve
// returns, also while an open request takes its time.
func TestServeStopEndsPlugins(t *testing.T) {
	config(t, testkit.Folders(t), false)
	dir := filepath.Join(os.Getenv(configEnv), pluginDir, "stubborn")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\ntrap '' TERM\nsleep 60 &\necho $! > \"$HOME/child\"\necho $$ > \"$HOME/own\"\nwait\n"
	for name, text := range map[string]string{"plugin.yaml": "command: [./run]\n", "run": script} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	address := listensFree(t)
	a := opened(t)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := served(ctx, a)
	pids := []int{pidOf(t, filepath.Join(dir, "data", "own")), pidOf(t, filepath.Join(dir, "data", "child"))}
	openRequest(t, address)
	cancel()
	if err := <-done; err != nil {
		t.Error(err)
	}

	// SIGKILL is on its way when serve returns.
	time.Sleep(stillRuns)
	for _, pid := range pids {
		if running(pid) {
			t.Errorf("process %d still runs", pid)
		}
	}
}

// Navidrome that does not answer is said as such: the work is done.
func TestServeStopNavidromeHangs(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "new album", ".mp3", 2)
	hang := make(chan struct{})
	withNavidrome(t, folders, false, func(http.ResponseWriter, *http.Request) { <-hang })
	t.Cleanup(func() { close(hang) }) // before the server is closed
	kontor(t, "preview", "new album")
	a := opened(t)
	// Applied before the stop, so that no time of a change counts against its
	// limit; Navidrome still has to hear of it.
	if err := a.changes.Apply(1); err != nil {
		t.Fatal(err)
	}
	release := make(chan struct{})
	begun := held(t, a.queue, release, func() error { return nil })
	log := logs(t)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := served(ctx, a)
	<-begun
	cancel()
	// Late enough that Navidrome's own limit is past that of serve.
	time.AfterFunc(4*time.Second, func() { close(release) })
	if err := <-done; err != nil {
		t.Error(err)
	}

	said := log.String()
	if !strings.Contains(said, "did not answer in time") || strings.Contains(said, "work still ran") {
		t.Errorf("log: %s", said)
	}
}

// While a long repair holds the start, the port is taken and nothing answers:
// that is not healthy.
func TestServeRepairNotHealthy(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "new album", ".mp3", 2)
	config(t, folders, false)
	kontor(t, "preview", "new album")
	address := listensFree(t)
	a := opened(t)
	interrupted(t, a, 1)

	locked, release := make(chan struct{}), make(chan struct{})
	go func() {
		_ = a.changes.Alone(func() error {
			close(locked)
			<-release
			return nil
		})
	}()
	<-locked

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := served(ctx, a)
	time.Sleep(stillRuns) // serve waits for the lock now
	if err := healthy(context.Background(), address); err == nil {
		t.Error("healthy during the repair")
	}

	close(release)
	waitFor(t, "the server", func() bool { return healthy(context.Background(), address) == nil })
	cancel()
	if err := <-done; err != nil {
		t.Error(err)
	}
}

// listen: "" is port 80, as for http.Server.
func TestServeListenEmpty(t *testing.T) {
	config(t, testkit.Folders(t), false)
	settingsText(t, func(text string) string { return text + "\nlisten: \"\"\n" })
	// Taken by the test, or not to be had at all: serve cannot have it.
	if taken, err := net.Listen("tcp", ":http"); err == nil {
		defer taken.Close()
	}
	a := opened(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := <-served(ctx, a); err == nil {
		t.Error("served elsewhere than on port 80")
	}
}

// A stop that came during the repair of the music begins no repair of another
// library.
func TestServeStoppedRepairsNoMore(t *testing.T) {
	folders := testkit.Folders(t)
	config(t, folders, false)
	settingsText(t, func(text string) string { return text + "\nlisten: 127.0.0.1:0\n" })
	books := addBooks(t, folders)
	kontor(t, "adopt", booksName)
	book := plannedBook(t, model.StateRunning)
	a := opened(t)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := <-served(ctx, a); err != nil {
		t.Fatal(err)
	}
	if exists(filepath.Join(books[model.RootLibrary], book)) {
		t.Error("the book was repaired after the stop")
	}
}
