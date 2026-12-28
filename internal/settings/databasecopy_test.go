package settings

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// The second folder of copies is none of those with music, nor the first one.
func TestDatabaseCopy(t *testing.T) {
	base, config := t.TempDir(), t.TempDir()
	for _, name := range []string{"in", "lib", "trash", "books", "books-trash"} {
		if err := os.MkdirAll(filepath.Join(base, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(base, "lib"), filepath.Join(base, "to-lib")); err != nil {
		t.Fatal(err)
	}
	text := strings.ReplaceAll("inbox: B/in\nlibrary: B/lib\ntrash: B/trash\nlibraries: [{name: books, kind: audiobook, library: B/books, trash: B/books-trash}]\ndatabase_copy: ", "B", base)

	for path, good := range map[string]bool{
		base + "/copies": true, config + "/second": true, base: true,
		"copies": false, config + "/backups": false, config + "/backups/": false, base + "/in": false,
		base + "/lib/x": false, base + "/to-lib/x": false, base + "/trash": false, base + "/books/x": false, base + "/books-trash": false,
	} {
		if err := os.WriteFile(filepath.Join(config, FileName), []byte(text+path+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(config); (err == nil) != good {
			t.Errorf("%s: %v", path, err)
		}
	}
}

// A disk that does not answer holds up no start; one that does is heeded.
func TestInTime(t *testing.T) {
	stuck := make(chan struct{})
	defer close(stuck)
	done := make(chan error, 1)
	go func() { done <- inTime(time.Millisecond, func() error { <-stuck; return errors.New("late") }) }()
	select {
	case err := <-done:
		if !errors.Is(err, errSlow) {
			t.Error(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the start hangs")
	}

	wrong := errors.New("lies in library")
	if err := inTime(time.Minute, func() error { return wrong }); !errors.Is(err, wrong) {
		t.Error(err)
	}
}

// A disk that hangs holds up no start, whether backup or the second copy is
// checked; the check asked for later says so.
func TestLoadHungDisk(t *testing.T) {
	for _, key := range []string{backupKey, "database_copy"} {
		config, base := t.TempDir(), t.TempDir()
		text := strings.ReplaceAll("inbox: B/in\nlibrary: B/lib\ntrash: B/trash\n"+key+": B/far\n", "B", base)
		for _, dir := range []string{"in", "lib", "trash", "far"} {
			if err := os.Mkdir(filepath.Join(base, dir), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(config, FileName), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}

		real, stuck, asked := statDir, make(chan struct{}), make(chan struct{}, 2)
		statDir = func(string) (os.FileInfo, error) {
			asked <- struct{}{}
			<-stuck
			runtime.Goexit() // no more reading of statDir once it is put back
			return nil, nil
		}
		type loaded struct {
			set Settings
			err error
		}
		done := make(chan loaded, 1)
		go func() {
			set, err := Load(config)
			done <- loaded{set, err}
		}()
		select {
		case got := <-done:
			if got.err != nil {
				t.Errorf("%s: %v", key, got.err)
			}
			<-asked
			if key == backupKey {
				if err := got.set.CheckBackup(config); !errors.Is(err, errSlow) {
					t.Errorf("asked later: %v", err)
				}
				<-asked
			}
		case <-time.After(3 * diskWait):
			t.Errorf("%s: the start hangs", key)
			<-asked
		}
		close(stuck)
		statDir = real
	}
}

// The health check needs the address alone, whatever the folders are.
func TestListenOf(t *testing.T) {
	config := t.TempDir()
	text := "inbox: /m/in\nlibrary: /m/lib\ntrash: /m/trash\nlisten: :9\ndatabase_copy: /m/lib/copies\npaths: {rules: [{path: $albumartist/$title}]}\n"
	if err := os.WriteFile(filepath.Join(config, FileName), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := ListenOf(config); err != nil || got != ":9" {
		t.Errorf("%q, %v", got, err)
	}
	if _, err := Load(config); err == nil || !strings.Contains(err.Error(), "lies in library") {
		t.Errorf("loaded: %v", err)
	}
}
