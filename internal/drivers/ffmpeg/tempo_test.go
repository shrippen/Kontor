package ffmpeg

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// drum writes one part of a track as ffmpeg would: a short tone on each beat.
func drum(t *testing.T, dir, name string, bpm float64) {
	t.Helper()
	var out []byte
	for i := range int(tempoPart.Seconds() * tempoRate) {
		since := math.Mod(float64(i)/tempoRate, 60/bpm)
		value := 20000 * math.Exp(-since*30) * math.Sin(2*math.Pi*200*since)
		out = binary.LittleEndian.AppendUint16(out, uint16(int16(value)))
	}
	if err := os.WriteFile(filepath.Join(dir, name), out, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestTempo(t *testing.T) {
	const length = 4 * time.Minute // the parts start at 37.5, 97.5 and 157.5 s
	dir := t.TempDir()
	drum(t, dir, "90", 90)
	drum(t, dir, "128", 128)
	if err := os.WriteFile(filepath.Join(dir, "silent"), make([]byte, 2*tempoRate*45), 0o644); err != nil {
		t.Fatal(err)
	}

	for name, c := range map[string]struct {
		body   string
		length time.Duration
		want   float64
	}{
		"slow":             {fmt.Sprintf("cat %s/90", dir), length, 90},
		"fast":             {fmt.Sprintf("cat %s/128", dir), length, 128},
		"silence":          {fmt.Sprintf("cat %s/silent", dir), length, 0},
		"too short":        {fmt.Sprintf("cat %s/90", dir), time.Minute, 0},
		"does not decode":  {"exit 1", length, 0},
		"no sound":         {"exit 0", length, 0},
		"one part differs": {fmt.Sprintf(`case "$*" in *"-ss 157.500"*) cat %s/90;; *) cat %s/128;; esac`, dir, dir), length, 0},
	} {
		got, err := fake(t, c.body).Tempo(context.Background(), "/x.flac", c.length)
		if err != nil || math.Abs(got-c.want) > 0.5 {
			t.Errorf("%s: %v %v, want %v", name, got, err, c.want)
		}
	}

	if _, err := fake(t, "kill -9 $$").Tempo(context.Background(), "/x.flac", length); !errors.Is(err, ErrStopped) {
		t.Errorf("killed: %v", err)
	}
}
