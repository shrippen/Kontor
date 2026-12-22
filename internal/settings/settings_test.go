package settings

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func load(t *testing.T, text string) (Settings, error) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return Load(dir)
}

func TestLoad(t *testing.T) {
	set, err := load(t, "inbox: /a/in\nlibrary: /a/lib/\ntrash: /a/library-trash\n")
	if err != nil {
		t.Fatal(err)
	}
	if !set.ReadOnly {
		t.Error("writes without being asked to")
	}
	if set.ScanEvery != 6*time.Hour {
		t.Errorf("scan_every %v", set.ScanEvery)
	}
	if set.Sure != 95 {
		t.Errorf("sure %d, want 95 (E-05)", set.Sure)
	}

	set, err = load(t, "inbox: /a/in\nlibrary: /a/lib/\ntrash: /a/library-trash\nscan_every: 30m\n")
	if err != nil || set.ScanEvery != 30*time.Minute {
		t.Errorf("scan_every 30m: %v %v", set.ScanEvery, err)
	}

	set, err = load(t, "inbox: /a/in\nlibrary: /a/lib/\ntrash: /a/library-trash\nsure: 90\n")
	if err != nil || set.Sure != 90 {
		t.Errorf("sure 90: %v %v", set.Sure, err)
	}
}

func TestLoadRefuses(t *testing.T) {
	for name, text := range map[string]string{
		"empty":          "",
		"relative":       "inbox: in\nlibrary: /lib\ntrash: /trash\n",
		"trash inside":   "inbox: /in\nlibrary: /lib\ntrash: /lib/trash\n",
		"same folder":    "inbox: /lib\nlibrary: /lib\ntrash: /trash\n",
		"unknown field":  "inbox: /in\nlibrary: /lib\ntrash: /trash\nreadonly: false\n",
		"scan too often": "inbox: /in\nlibrary: /lib\ntrash: /trash\nscan_every: 10s\n",
		"sure too low":   "inbox: /in\nlibrary: /lib\ntrash: /trash\nsure: 50\n",
		"sure over 100":  "inbox: /in\nlibrary: /lib\ntrash: /trash\nsure: 101\n",
	} {
		if _, err := load(t, text); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestNavidrome(t *testing.T) {
	const folders = "inbox: /a/in\nlibrary: /a/lib\ntrash: /a/trash\n"
	set, err := load(t, folders)
	if err != nil || set.Navidrome != "" || set.NavidromeLibrary != 1 {
		t.Errorf("default: %q %d %v", set.Navidrome, set.NavidromeLibrary, err)
	}
	set, err = load(t, folders+"navidrome: https://music.example:4533/navi\nnavidrome_library: 3\n")
	if err != nil || set.Navidrome != "https://music.example:4533/navi" || set.NavidromeLibrary != 3 {
		t.Errorf("set: %q %d %v", set.Navidrome, set.NavidromeLibrary, err)
	}

	for _, line := range []string{"navidrome_library: 0", "navidrome_library: -1"} {
		if _, err := load(t, folders+line+"\n"); err == nil {
			t.Errorf("%s: accepted", line)
		}
	}
	for _, address := range []string{"navi:4533", "ftp://navi", "http://", "http://navi/?u=a", "http://navi/#x",
		"http://admin:hunter2@navi", "admin:hunter2@navi", "http://admin:12/hunter2@navi", "http://admin:hunter2 x@navi", "http://navi:hunter2"} {
		_, err := load(t, folders+"navidrome: \""+address+"\"\n")
		if err == nil {
			t.Errorf("%s: accepted", address)
		} else if strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%s: repeated in %v", address, err)
		}
	}
}
