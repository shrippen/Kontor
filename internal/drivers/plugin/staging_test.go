package plugin

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func TestStaging(t *testing.T) {
	s := NewStaging(filepath.Join(t.TempDir(), "staging"))
	dir, err := s.Make(7)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "1.flac"), []byte("music"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.Plain(s.Fresh(7)); err != nil {
		t.Error(err)
	}
	file, err := s.Open(s.Fresh(7), "1.flac")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if text, err := io.ReadAll(file); err != nil || string(text) != "music" {
		t.Errorf("%q %v", text, err)
	}

	// What is kept outlives another try, which starts empty.
	if err := s.Keep(7); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Make(7); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Open(s.Fresh(7), "1.flac"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("left over: %v", err)
	}
	if err := s.DropFresh(7); err != nil {
		t.Error(err)
	}
	if kept, err := s.Open(s.Name(7), "1.flac"); err != nil {
		t.Error(err)
	} else {
		kept.Close()
	}
	if err := s.Drop(7); err != nil {
		t.Error(err)
	}
	if err := s.Plain(s.Name(7)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("not dropped: %v", err)
	}
}

// Links and pipes are refused; what leads out does not open either.
func TestStagingOdd(t *testing.T) {
	secret := filepath.Join(t.TempDir(), "kontor.db")
	if err := os.WriteFile(secret, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, make := range map[string]func(dir string) (string, error){
		"link out": func(dir string) (string, error) { return "1.flac", os.Symlink(secret, filepath.Join(dir, "1.flac")) },
		"link in": func(dir string) (string, error) {
			return "1.flac", errors.Join(os.WriteFile(filepath.Join(dir, "2.flac"), nil, 0o600), os.Symlink("2.flac", filepath.Join(dir, "1.flac")))
		},
		"folder": func(dir string) (string, error) {
			return "CD1/kontor.db", os.Symlink(filepath.Dir(secret), filepath.Join(dir, "CD1"))
		},
		"pipe": func(dir string) (string, error) { return "1.flac", unix.Mkfifo(filepath.Join(dir, "1.flac"), 0o600) },
	} {
		s := NewStaging(t.TempDir())
		dir, err := s.Make(1)
		if err != nil {
			t.Fatal(err)
		}
		rel, err := make(dir)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Plain(s.Fresh(1)); !errors.Is(err, ErrOdd) {
			t.Errorf("%s: plain says %v", name, err)
		}
		if file, err := s.Open(s.Fresh(1), rel); err == nil && name != "link in" {
			file.Close()
			t.Errorf("%s: opened", name)
		}
	}
	s := NewStaging(t.TempDir())
	if _, err := s.Make(1); err != nil {
		t.Fatal(err)
	}
	if file, err := s.Open(s.Fresh(1), "../../etc/passwd"); err == nil {
		file.Close()
		t.Error("a path out was opened")
	}
}

// A crash while what is kept is replaced leaves the old or the new.
func TestMend(t *testing.T) {
	for state, want := range map[string]string{"before": "old", "after": "new"} {
		root := t.TempDir()
		s := NewStaging(root)
		put := func(folder, text string) {
			t.Helper()
			dir := filepath.Join(root, folder)
			if err := errors.Join(os.Mkdir(dir, 0o700), os.WriteFile(filepath.Join(dir, "1.flac"), []byte(text), 0o600)); err != nil {
				t.Fatal(err)
			}
		}
		put("7-old", "old")
		if state == "before" {
			put("7-new", "new")
		} else {
			put("7", "new")
		}
		if err := s.Mend(7); err != nil {
			t.Fatal(err)
		}
		if got, err := os.ReadFile(filepath.Join(root, "7", "1.flac")); err != nil || string(got) != want {
			t.Errorf("%s: %q %v", state, got, err)
		}
		if _, err := os.Stat(filepath.Join(root, "7-old")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s: the old one stays: %v", state, err)
		}
	}
}
