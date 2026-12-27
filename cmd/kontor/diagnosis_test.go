package main

import (
	"context"
	"errors"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/services/jobs"
	"kontor/internal/testkit"
)

// The report of the program as it is wired holds no key, address or folder.
func TestDiagnosisOfTheProgram(t *testing.T) {
	const secret = "zzgeheim"
	for _, name := range envNames {
		if name != configEnv {
			t.Setenv(name, "https://"+secret+".example/"+secret)
		}
	}
	folders := testkit.Folders(t)
	config(t, folders, true)

	a := opened(t)
	a.askMachine(t.Context())

	// A job that waits and one that failed, both for something of the user's.
	queued(t, a.follows, secret+" waits")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go a.queue.Serve(ctx)
	queued(t, a.queue, secret+" fails")
	for a.queue.Busy("inbox.store", secret+" fails") {
		time.Sleep(time.Millisecond)
	}

	text, err := a.health.Diagnose()
	if err != nil {
		t.Fatal(err)
	}

	host, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{secret, host, os.Getenv(configEnv), folders[model.RootLibrary], folders[model.RootInbox]} {
		if private != "" && strings.Contains(string(text), private) {
			t.Errorf("%q is in the report:\n%s", private, text)
		}
	}
	for _, want := range []string{"KONTOR_LASTFM_KEY: true", "ffmpeg: ", "fpcalc: ", "rsync: ", "keyfinder-cli: ", "container: ", "kind: inbox.store"} {
		if !strings.Contains(string(text), want) {
			t.Errorf("no %q:\n%s", want, text)
		}
	}
}

// queued adds a job that fails once a queue runs it.
func queued(t *testing.T, queue *jobs.Queue, key string) {
	t.Helper()
	fail := func(context.Context) error { return errors.New("cannot read " + key) }
	if err := queue.Add(jobs.Job{Kind: "inbox.store", Key: key, Run: fail}); err != nil {
		t.Fatal(err)
	}
}

// Every variable of wire.go is one the report tells of.
func TestDiagnosisKnowsAllVariables(t *testing.T) {
	code, err := os.ReadFile("wire.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, found := range regexp.MustCompile(`"(KONTOR_\w+)"`).FindAllStringSubmatch(string(code), -1) {
		if !slices.Contains(envNames, found[1]) {
			t.Errorf("%s is not in envNames", found[1])
		}
	}
}
