package settings

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// prefer_release: what is left out stays as preset, unknown values are refused.
func TestPreferRelease(t *testing.T) {
	const folders = "inbox: /a\nlibrary: /b\ntrash: /c\n"
	preset := defaultPreferRelease()

	for name, c := range map[string]struct {
		section string
		want    PreferRelease
		refused string
	}{
		"left out":       {"", preset, ""},
		"one key":        {"prefer_release: {country: [de, XW]}", PreferRelease{Status: preset.Status, Country: []string{"de", "XW"}, Date: DateEarliest}, ""},
		"all":            {"prefer_release: {status: [promotion], format: [Vinyl, Digital Media], date: latest}", PreferRelease{Status: []string{"promotion"}, Format: []string{"Vinyl", "Digital Media"}, Date: DateLatest}, ""},
		"no status":      {"prefer_release: {status: []}", PreferRelease{Status: []string{}, Date: DateEarliest}, ""},
		"unknown status": {"prefer_release: {status: [Offical]}", PreferRelease{}, "status"},
		"unknown format": {"prefer_release: {format: [LP]}", PreferRelease{}, "format"},
		"unknown land":   {"prefer_release: {country: [UK]}", PreferRelease{}, "country"},
		"unknown date":   {"prefer_release: {date: newest}", PreferRelease{}, "date"},
		"unknown key":    {"prefer_release: {label: [x]}", PreferRelease{}, "label"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, FileName), []byte(folders+c.section), 0o600); err != nil {
				t.Fatal(err)
			}
			set, err := Load(dir)
			if c.refused != "" {
				if err == nil || !strings.Contains(err.Error(), c.refused) {
					t.Errorf("error %v", err)
				}
				return
			}
			if err != nil || !reflect.DeepEqual(set.PreferRelease, c.want) {
				t.Errorf("%+v %v", set.PreferRelease, err)
			}
		})
	}
}
