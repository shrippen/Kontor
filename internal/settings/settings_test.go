package settings

import (
	"os"
	"path/filepath"
	"testing"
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
}

func TestLoadRefuses(t *testing.T) {
	for name, text := range map[string]string{
		"empty":         "",
		"relative":      "inbox: in\nlibrary: /lib\ntrash: /trash\n",
		"trash inside":  "inbox: /in\nlibrary: /lib\ntrash: /lib/trash\n",
		"same folder":   "inbox: /lib\nlibrary: /lib\ntrash: /trash\n",
		"unknown field": "inbox: /in\nlibrary: /lib\ntrash: /trash\nreadonly: false\n",
	} {
		if _, err := load(t, text); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
