package books

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"kontor/internal/model"
	"kontor/internal/testkit"
)

// Chapters of a book of many mp3 are found by the same lengths the catalogue
// summed up: without the silence their encoder added.
func TestHearChaptersOfMP3(t *testing.T) {
	const parts = 60
	s, dir := fresh(t)
	sample, err := os.ReadFile("../../testkit/testdata/silence.mp3")
	if err != nil {
		t.Fatal(err)
	}
	for i := range parts {
		write(t, filepath.Join(dir, "Ann/Fog", fmt.Sprintf("%03d.mp3", i+1)), string(sample))
	}
	scanned(t, s, Result{Books: 1, Read: 1})

	sound, err := s.Sound(novels, "Ann/Fog")
	if err != nil || len(sound.Cues) != parts {
		t.Fatal(len(sound.Cues), err)
	}
	for i, cue := range sound.Cues {
		if cue.File != i || cue.At != 0 {
			t.Fatalf("chapter %d is %v into %s", i+1, cue.At, sound.Files[cue.File].Name)
		}
	}
}

// The files of a book are heard in the order they are read in, here by their
// tags, not by their names.
func TestHearOrder(t *testing.T) {
	s, dir := fresh(t)
	names := []string{"Prolog.mp3", "Anfang.mp3", "Ende.mp3"}
	for i, name := range names {
		testkit.Audio(t, filepath.Join(dir, "Ann/Fog", name), model.Tags{"TRACKNUMBER": {fmt.Sprint(i + 1)}})
	}
	scanned(t, s, Result{Books: 1, Read: 1})

	sound, err := s.Sound(novels, "Ann/Fog")
	if err != nil {
		t.Fatal(err)
	}
	var files, chapters []string
	for _, file := range sound.Files {
		files = append(files, file.Name)
	}
	for _, cue := range sound.Cues {
		chapters = append(chapters, sound.Files[cue.File].Name)
	}
	if fmt.Sprint(files) != fmt.Sprint(names) || fmt.Sprint(chapters) != fmt.Sprint(names) {
		t.Errorf("files %v, chapters in %v, want %v", files, chapters, names)
	}
}
