package audio_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.senan.xyz/taglib"

	"kontor/internal/files/audio"
	"kontor/internal/model"
	"kontor/internal/testkit"
)

func sum(t *testing.T, path string) string {
	t.Helper()
	got, err := audio.Sum(path)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// Tags of any size leave the sum alone; a lost byte at the end does not.
func TestSum(t *testing.T) {
	for _, ext := range testkit.Formats {
		path := filepath.Join(t.TempDir(), "x"+ext)
		testkit.Audio(t, path, model.Tags{"TITLE": {"a"}})
		before := sum(t, path)

		if err := taglib.WriteTags(path, model.Tags{"LYRICS": {strings.Repeat("la ", 50_000)}}, 0); err != nil {
			t.Fatal(err)
		}
		if got := sum(t, path); got != before {
			t.Errorf("%s: tags change the sum", ext)
		}

		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		// Some keep their tags behind the sound: cut into the sound itself.
		cut := len(data) - 1
		switch ext {
		case ".m4a", ".m4b":
			cut = strings.Index(string(data), "mdat") + 6
		case ".wav", ".aiff":
			cut = 1000
		}
		if err := os.WriteFile(path, data[:cut], 0o644); err != nil {
			t.Fatal(err)
		}
		if got, err := audio.Sum(path); err == nil && got == before {
			t.Errorf("%s: a file cut short passes", ext)
		}
	}
}

func TestSumRefusesUnknown(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.ape")
	if err := os.WriteFile(path, []byte("MAC "), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := audio.Sum(path); !errors.Is(err, audio.ErrFormat) {
		t.Errorf("got %v", err)
	}
}
