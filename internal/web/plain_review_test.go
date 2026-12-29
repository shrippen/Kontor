package web

import (
	"bytes"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"kontor/internal/files/apply"
	"kontor/internal/i18n"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/albumcare"
	"kontor/internal/services/change"
	"kontor/internal/testkit"
)

// The names of files and folders do not choose the sentence.
func TestPlainNames(t *testing.T) {
	for stored, want := range map[string]string{
		"copy inbox:auto/target exists/1.flac: write: no space left on device":     "Der Speicherplatz ist voll.",
		"copy inbox:auto/Fog/connection refused.flac: taglib: cannot save":         "Das hat nicht geklappt.",
		"open /music/path rule/no audio files.flac: permission denied":             "keine Rechte",
		"move library:Ann/this album was imported already to trash:x: busy indeed": "Das hat nicht geklappt.",
	} {
		if got := plainText(i18n.German, stored).Said; !strings.Contains(got, want) {
			t.Errorf("%q\n\t got %q\n\twant %q", stored, got, want)
		}
	}
}

// Names the errors quote are shown as they are.
func TestPlainQuoted(t *testing.T) {
	for stored, want := range map[string]string{
		`cannot tell which file is which track: inbox:auto/x/01.flac is called "Say \"Hi\"" like track 2 of the release, not track 1`: `heißt „Say "Hi"“`,
		`cannot plan: two files for "Ann/Fog/Say \"Hi\".flac"`:                                                                        `„Say "Hi".flac“`,
	} {
		if got := plainText(i18n.German, stored).Said; !strings.Contains(got, want) {
			t.Errorf("%q\n\t got %q\n\twant %q", stored, got, want)
		}
	}
}

// A library of audiobooks that takes nothing in is named, with the command
// that helps.
func TestPlainAdopt(t *testing.T) {
	for _, name := range []string{"Romane", "Krimis"} {
		for what, want := range map[string]struct {
			known, file bool
			said        []string
		}{
			"unnamed":       {file: true, said: []string{"noch nicht", `kontor adopt "` + name + `"`}},
			"unnamed empty": {said: []string{"noch nicht", "leer", `kontor adopt "` + name + `"`}},
			"other":         {known: true, file: true, said: []string{"nicht der", `kontor adopt "` + name + `"`}},
			"unused":        {known: true, said: []string{"leer", "kontor.yaml"}},
		} {
			t.Run(name+" "+what, func(t *testing.T) {
				d := testkit.Database(t)
				folders := testkit.Folders(t)
				if want.file {
					testkit.Audio(t, filepath.Join(folders[model.RootLibrary], "Ann/x/1.flac"), nil)
				}
				mark := repos.NewMark(d).Of(name)
				if want.known {
					if err := mark.Set("another"); err != nil {
						t.Fatal(err)
					}
				}
				err := change.New(repos.NewChanges(d).Of(name), mark, apply.New(folders, apply.Writable), folders).Writable()
				if err == nil {
					t.Fatal("writable")
				}

				got := plainText(i18n.German, name+": "+err.Error()).Said
				for _, part := range append(want.said, "„"+name+"“") {
					if !strings.Contains(got, part) {
						t.Errorf("%q\n\t got %q\n\twant %q", err, got, part)
					}
				}
			})
		}
	}
}

// An album left out for an unknown error keeps its words.
func TestPlainLeftOut(t *testing.T) {
	var out bytes.Buffer
	skip := albumcare.Skip{Folder: "Ann/Fog", Why: "failed", Err: errors.New("rsync: exit status 23")}
	if err := parse()["durchgang"].ExecuteTemplate(&out, "left-out", []any{i18n.German, skip}); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); !strings.Contains(got, "rsync: exit status 23") || strings.Contains(got, "callout") {
		t.Errorf("left out: %s", got)
	}
}
