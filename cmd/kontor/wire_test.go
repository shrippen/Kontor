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
	"strings"
	"testing"
	"time"

	"kontor/internal/testkit"
)

// A start that cannot wire the program says what is wrong. Rules are read
// before the database: with broken ones none is made.
func TestOpenRefused(t *testing.T) {
	books := "\nlibraries:\n  - { name: books, kind: audiobook, library: /nowhere/books, trash: /nowhere/trash, paths: { rules: [] } }\n"
	cases := []struct {
		name, want string
		change     func(string) string
	}{
		{"settings", "field nonsense not found", func(old string) string { return old + "\nnonsense: 1\n" }},
		{"music rules", "kontor.yaml: ", func(old string) string { return strings.Replace(old, "max_name: 200", "max_name: -1", 1) }},
		{"book rules", `kontor.yaml: library "books": `, func(old string) string { return old + books }},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			config(t, testkit.Folders(t), true)
			database := filepath.Join(os.Getenv(configEnv), dbName)
			if err := os.Remove(database); err != nil {
				t.Fatal(err)
			}
			settingsText(t, c.change)

			err := run(context.Background(), []string{"changes"}, io.Discard)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("got %v, want %q", err, c.want)
			}
			if exists(database) {
				t.Error("a database was made")
			}
		})
	}
}

func TestOpenNoDatabase(t *testing.T) {
	config(t, testkit.Folders(t), true)
	database := filepath.Join(os.Getenv(configEnv), dbName)
	if err := os.WriteFile(database, []byte(strings.Repeat("no database ", 100)), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := run(context.Background(), []string{"changes"}, io.Discard); err == nil {
		t.Error("a broken database was opened")
	}
}

// What imports go without for lack of a key is told by the server alone, not
// ahead of the answer of every command.
func TestKeyNotesAtServe(t *testing.T) {
	config(t, testkit.Folders(t), true)
	settingsText(t, func(old string) string {
		return strings.Replace(old, "genres: false", "genres: true\nfingerprint: true\nlisten: 127.0.0.1:0", 1)
	})
	for _, name := range []string{lastfmKeyEnv, acoustidKeyEnv, acoustidUserEnv} {
		t.Setenv(name, "")
	}
	var log bytes.Buffer
	was := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	defer slog.SetDefault(was)
	notes := []string{"importing without genres", "searching without fingerprints"}

	kontor(t, "changes")
	for _, note := range notes {
		if strings.Contains(log.String(), note) {
			t.Errorf("changes: %s", log.String())
		}
	}

	ctx, stop := context.WithCancel(context.Background())
	stop()
	if err := run(ctx, []string{"serve"}, io.Discard); err != nil {
		t.Fatal(err)
	}
	for _, note := range notes {
		if strings.Count(log.String(), note) != 1 {
			t.Errorf("serve lacks %q: %s", note, log.String())
		}
	}
}

// The server and the pace of kontor.yaml are those that are used.
func TestMusicBrainzMirror(t *testing.T) {
	const publicPace = time.Second
	asked := make(chan time.Time, 100)
	mirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked <- time.Now()
		w.Write([]byte(`{"releases":[]}`))
	}))
	t.Cleanup(mirror.Close)
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "new album", ".mp3", 2)
	config(t, folders, true)
	settingsText(t, func(old string) string {
		return "musicbrainz: { url: " + mirror.URL + "/ws/2/, per_second: 50 }\n" + old
	})

	// It finds nothing, which may be told as an error.
	_ = run(context.Background(), []string{"search", "new album"}, io.Discard)
	close(asked)

	last, ok := <-asked
	if !ok {
		t.Fatal("the mirror was not asked")
	}
	for next := range asked {
		if next.Sub(last) < publicPace/2 {
			return
		}
		last = next
	}
	t.Error("the pace is not that of kontor.yaml")
}
