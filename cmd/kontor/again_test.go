package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kontor/internal/services/setup"
	"kontor/internal/settings"
)

// noKeys is a store without any.
type noKeys struct{}

func (noKeys) All() (map[string][]byte, error) { return nil, nil }
func (noKeys) Put(map[string][]byte) error     { return nil }

// keyring holds these keys: name, value, name, value.
func keyring(pairs ...string) *setup.Ring {
	given := map[string]string{}
	for i := 0; i+1 < len(pairs); i += 2 {
		given[pairs[i]] = pairs[i+1]
	}
	return setup.NewRing(keyEnvs, func(name string) string { return given[name] }, "", noKeys{})
}

// Settings saved on a page that keep Kontor from running are taken back, and it
// is to start again.
func TestServeTakesSettingsBack(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("KONTOR_CONFIG", dir)
	path := filepath.Join(dir, settings.FileName)
	good := "inbox: " + dir + "/in\nlibrary: " + dir + "/lib\ntrash: " + dir + "/trash\n"
	before := filepath.Join(dir, "before.yaml")
	for file, text := range map[string]string{path: good + "sure: 1\n", before: good} {
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := settings.TryOut(dir, before); err != nil {
		t.Fatal(err)
	}

	if err := serveOnTrial(t.Context()); !errors.Is(err, errAgain) {
		t.Fatal("it does not start again:", err)
	}
	if data, _ := os.ReadFile(path); string(data) != good {
		t.Errorf("kontor.yaml is now %s", data)
	}
	if why := settings.TakenBack(dir); !strings.Contains(why, "sure") {
		t.Errorf("why: %q", why)
	}
}

// Settings the owner wrote by hand are left alone.
func TestServeKeepsOwnSettings(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("KONTOR_CONFIG", dir)
	path := filepath.Join(dir, settings.FileName)
	if err := os.WriteFile(path, []byte("sure: 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := serveOnTrial(t.Context()); err == nil || errors.Is(err, errAgain) {
		t.Error("it is to start again:", err)
	}
	if data, _ := os.ReadFile(path); string(data) != "sure: 1\n" {
		t.Errorf("kontor.yaml is now %s", data)
	}
}
