package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
