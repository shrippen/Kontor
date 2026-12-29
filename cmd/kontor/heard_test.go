package main

import (
	"os/exec"
	"slices"
	"testing"

	"kontor/internal/drivers/fpcalc"
	"kontor/internal/model"
	"kontor/internal/testkit"
)

// Tags are checked against the sound only when kontor.yaml asks for it and both
// keys are there; the client of AcoustID is the one the search uses (#290).
func TestSoundCheckWired(t *testing.T) {
	if _, err := exec.LookPath(fpcalc.Program); err != nil {
		t.Skip(err)
	}
	for name, c := range map[string]struct {
		line, key string
		on        bool
	}{
		"neither":    {"", "", false},
		"no setting": {"", "key", false},
		"no key":     {"check_sound: true", "", false},
		"both":       {"check_sound: true", "key", true},
	} {
		t.Run(name, func(t *testing.T) {
			config(t, testkit.Folders(t), true)
			settingsText(t, func(old string) string { return c.line + "\nfingerprint: false\n" + old })
			t.Setenv(acoustidKeyEnv, c.key)
			t.Setenv(acoustidUserEnv, c.key)
			a, err := open()
			if err != nil {
				t.Fatal(err)
			}
			defer a.db.Close()

			if on := !private(a.library, "sound", "finder").IsNil(); on != c.on {
				t.Error("checking:", on)
			}
			if told := slices.Contains(a.outside.names(), model.ServiceAcoustID); told != c.on {
				t.Error("on the page of health:", told)
			}
		})
	}
}
