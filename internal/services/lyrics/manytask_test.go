package lyrics_test

import (
	"errors"
	"testing"

	"kontor/internal/services/lyrics"
)

// A run over many albums keeps what an album is to get as before, and its task
// does that: asked for now or back after a restart.
func TestManyTask(t *testing.T) {
	data, err := lyrics.TaskData(lyrics.WordsSure, "x")
	if err != nil || string(data) != `{"do":"sure","stamp":"x"}` {
		t.Fatalf("%s %v", data, err)
	}

	w := newWorld(t, map[string]string{"one.txt": "plain"})
	plains, err := w.words.Plains(0)
	if err != nil || len(plains.Albums) != 1 {
		t.Fatalf("%+v %v", plains, err)
	}
	// Nothing sure was found, so writing the sure texts is stale.
	if err := w.words.ManyTask(album, data)(1); !errors.Is(err, lyrics.ErrStale) {
		t.Errorf("sure: %v", err)
	}
	data = []byte(`{"do":"convert","stamp":"` + plains.Albums[0].Stamp + `"}`)
	if err := w.words.ManyTask(album, data)(1); err != nil {
		t.Fatal(err)
	}
	if got := w.files(); got["one.lrc"] == "" || got["one.txt"] != "" {
		t.Errorf("not converted: %v", got)
	}
}
