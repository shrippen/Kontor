package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/testkit"
)

func TestTokenCommand(t *testing.T) {
	config(t, testkit.Folders(t), true)
	secret := strings.TrimSpace(kontor(t, "token", "new", "script"))
	if !strings.HasPrefix(secret, "kontor_") {
		t.Fatal(secret)
	}
	if list := kontor(t, "token"); !strings.Contains(list, "\tscript\n") || strings.Contains(list, secret) {
		t.Errorf("list:\n%s", list)
	}
	kontor(t, "token", "revoke", "1")
	if list := kontor(t, "token"); list != "" {
		t.Errorf("after revoking:\n%s", list)
	}
	// Made in a sign-in from a provider that kontor.yaml no longer names.
	a, err := open()
	if err != nil {
		t.Fatal(err)
	}
	err = repos.NewAuth(a.db).AddToken("hers", "hash", "https://auth.example.org ann-7", model.TokenWrites, time.Now())
	if err := errors.Join(err, a.db.Close()); err != nil {
		t.Fatal(err)
	}
	if list := kontor(t, "token"); !strings.Contains(list, "\tbarred\thers\n") {
		t.Errorf("not told that it is barred:\n%s", list)
	}
	kontor(t, "token", "revoke", "2")
	for _, args := range [][]string{{"token", "new"}, {"token", "new", "--write"}, {"token", "drop", "1"}, {"token", "revoke", "x"}, {"token", "revoke", "1"}} {
		if err := run(context.Background(), args, io.Discard); err == nil {
			t.Errorf("%v: no error", args)
		}
	}
}

// "Scan" of the API has the running server read the library before its time.
func TestScanByAPI(t *testing.T) {
	folders := testkit.Folders(t)
	config(t, folders, true)
	secret := strings.TrimSpace(kontor(t, "token", "new", "script"))
	a, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer a.db.Close()

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { a.rescan(ctx); close(done) }()
	defer func() { cancel(); <-done; a.running.Wait() }()
	until := func(ok func() bool) {
		t.Helper()
		for deadline := time.Now().Add(waitLimit); !ok(); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatal("timed out")
			}
		}
	}
	until(func() bool { return !a.library.Progress().Ended.IsZero() }) // the scan at the start

	testkit.Audio(t, filepath.Join(folders[model.RootLibrary], "Bo/Quiet/01.mp3"), model.Tags{"ALBUM": {"Quiet"}})
	pulse := repos.NewPulse(a.db)
	defer pulse.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/scan", nil)
	req.Header.Set("Authorization", "Bearer "+secret)
	answer := httptest.NewRecorder()
	a.pages(pulse).ServeHTTP(answer, req)
	if answer.Code != http.StatusAccepted {
		t.Fatal(answer.Code, answer.Body)
	}
	until(func() bool {
		cards, err := a.library.Cards()
		return err == nil && len(cards) == 1
	})
}
