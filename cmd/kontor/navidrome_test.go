package main

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"kontor/internal/files"
	"kontor/internal/testkit"
)

const albumTarget = "1:Old Artist/[1999] old album"

// navi is a stand-in for Navidrome that notes each startScan.
type navi struct {
	mu    sync.Mutex
	scans [][]string
}

// withNavidrome sets up folders, a config that names the server and the
// login, and returns what the server is asked.
func withNavidrome(t *testing.T, folders files.Folders, readOnly bool, handle http.HandlerFunc) *navi {
	t.Helper()
	got := &navi{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if handle != nil {
			handle(w, r)
			return
		}
		if r.URL.Path == "/rest/startScan" {
			if err := r.ParseForm(); err != nil {
				t.Error(err)
			}
			got.mu.Lock()
			got.scans = append(got.scans, r.PostForm["target"])
			got.mu.Unlock()
		}
		io.WriteString(w, `{"subsonic-response":{"status":"ok"}}`)
	}))
	t.Cleanup(srv.Close)

	t.Setenv(navidromeUserEnv, "admin")
	t.Setenv(navidromePasswordEnv, "hunter2")
	config(t, folders, readOnly)
	name := filepath.Join(os.Getenv(configEnv), "kontor.yaml")
	text, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	text = append(text, "\nnavidrome: "+srv.URL+"\nlisten: 127.0.0.1:0\n"...)
	if err := os.WriteFile(name, text, 0o600); err != nil {
		t.Fatal(err)
	}
	return got
}

func (n *navi) want(t *testing.T, what string, want ...[]string) {
	t.Helper()
	n.mu.Lock()
	defer n.mu.Unlock()
	if !slices.EqualFunc(n.scans, want, slices.Equal) {
		t.Errorf("%s: asked %q, want %q", what, n.scans, want)
	}
	n.scans = nil
}

// syncBuffer collects the log.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func logs(t *testing.T) *syncBuffer {
	t.Helper()
	out := &syncBuffer{}
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(out, nil)))
	t.Cleanup(func() { slog.SetDefault(before) })
	return out
}

func TestCommandsTellNavidrome(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "new album", ".mp3", 2)
	got := withNavidrome(t, folders, false, nil)

	kontor(t, "preview", "new album")
	kontor(t, "changes")
	got.want(t, "preview")

	kontor(t, "apply", "1")
	got.want(t, "apply", []string{albumTarget})

	// A command that does nothing asks nothing.
	if err := run(context.Background(), []string{"apply", "1"}, io.Discard); err == nil {
		t.Fatal("applied twice")
	}
	got.want(t, "second apply")

	kontor(t, "undo", "1")
	got.want(t, "undo", []string{albumTarget})
}

func TestNavidromeNotTold(t *testing.T) {
	for name, c := range map[string]struct {
		readOnly bool
		unset    string
	}{
		"read-only":   {readOnly: true},
		"no user":     {unset: navidromeUserEnv},
		"no password": {unset: navidromePasswordEnv},
	} {
		t.Run(name, func(t *testing.T) {
			folders := testkit.Folders(t)
			testkit.Album(t, folders, "new album", ".mp3", 2)
			got := withNavidrome(t, folders, c.readOnly, nil)
			if c.unset != "" {
				t.Setenv(c.unset, "")
			}
			kontor(t, "preview", "new album")
			err := run(context.Background(), []string{"apply", "1"}, io.Discard)
			if (err != nil) != c.readOnly {
				t.Errorf("apply: %v", err)
			}
			got.want(t, "apply")
		})
	}
}

// Without an address nothing is wired, login or not.
func TestNoAddress(t *testing.T) {
	t.Setenv(navidromeUserEnv, "admin")
	t.Setenv(navidromePasswordEnv, "hunter2")
	config(t, testkit.Folders(t), false)
	a, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer a.db.Close()
	if a.refresh != nil {
		t.Error("tells a server that is not named")
	}
}

// A server that refuses or is gone is a warning; the command stays done.
func TestCommandSurvivesNavidrome(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "new album", ".mp3", 2)
	withNavidrome(t, folders, false, func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, `{"subsonic-response":{"status":"failed","error":{"code":40}}}`)
	})
	log := logs(t)

	kontor(t, "preview", "new album")
	out := kontor(t, "apply", "1")
	if !strings.Contains(out, "change 1 applied") {
		t.Errorf("out: %s", out)
	}
	if !strings.Contains(log.String(), "wrong user or password") || strings.Contains(log.String(), "hunter2") {
		t.Errorf("log: %s", log)
	}
}

// Stopping the server asks for what still waits.
func TestServerStopTells(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "new album", ".mp3", 2)
	got := withNavidrome(t, folders, false, nil)
	kontor(t, "preview", "new album")

	a, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer a.db.Close()
	ctx, cancel := context.WithCancel(context.Background())
	stop := a.tellNavidrome(ctx)
	cancel() // requests still served may change files after the signal
	if err := a.changes.Apply(1); err != nil {
		t.Fatal(err)
	}
	got.want(t, "within the quiet time")

	stop()
	got.want(t, "stop", []string{albumTarget})
}

func TestServeWarnsWithoutLogin(t *testing.T) {
	folders := testkit.Folders(t)
	withNavidrome(t, folders, false, nil)
	t.Setenv(navidromePasswordEnv, "")
	log := logs(t)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := run(ctx, []string{"serve"}, io.Discard); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(log.String(), "NOT told"); n != 1 {
		t.Errorf("%d warnings: %s", n, log)
	}
}
