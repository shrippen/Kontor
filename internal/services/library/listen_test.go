package library_test

import (
	"context"
	"errors"
	"testing"

	"kontor/internal/model"
	"kontor/internal/services/library"
)

// Listening only reads: a library with nothing that changes, as while
// read-only, is heard too. Without ffmpeg only what browsers play.
func TestListenWithoutChanges(t *testing.T) {
	w := newWorld(t)
	w.audio(t, "Ann/Fog/1.flac", model.Tags{"TITLE": {"Rain"}})
	if _, err := w.library.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}

	tone, err := w.library.Listen("Ann/Fog", "1.flac", library.AsItIs)
	if err != nil || tone.Type != "audio/flac" || tone.File == nil || tone.Convert != nil {
		t.Fatalf("%+v %v", tone, err)
	}
	tone.File.Close()

	if _, err := w.library.Listen("Ann/Fog", "1.flac", library.Converted); !errors.Is(err, library.ErrNoPlayer) {
		t.Errorf("without ffmpeg: %v", err)
	}
	if _, err := w.library.Listen("Ann/Fog", "2.flac", library.AsItIs); !errors.Is(err, library.ErrNoTrack) {
		t.Errorf("unknown: %v", err)
	}
}
