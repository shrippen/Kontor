package library_test

import (
	"context"
	"errors"
	"testing"

	"kontor/internal/drivers/ffmpeg"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// deaf fails to listen.
type deaf struct{ err error }

func (d deaf) EndLevel(context.Context, string) (float64, error) { return -90, d.err }

// An MP3 without a frame count that ends inside a frame is frayed if it faded
// out; else, and without an answer, it stays cut.
func TestCheckSoundEnds(t *testing.T) {
	for name, c := range map[string]struct {
		end     testkit.Ending
		ears    scan.Ears
		damaged int
	}{
		"faded":          {testkit.Faded, nil, 0},
		"loud":           {testkit.Loud, nil, 1},
		"no ffmpeg":      {testkit.Faded, deaf{ffmpeg.ErrMissing}, 1},
		"ffmpeg fails":   {testkit.Faded, deaf{errors.New("no")}, 1},
		"without a word": {testkit.Faded, noEars{}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.audio(t, "A/1.mp3", model.Tags{"TITLE": {"One"}})
			testkit.Broken(t, w.path("A/1.mp3"), c.end)
			w.scan(t, library.Result{Albums: 1, Read: 1})
			switch c.ears.(type) {
			case noEars:
			case nil:
				client, err := ffmpeg.New(ffmpeg.Program)
				if err != nil {
					t.Skip(err)
				}
				w.library.UseEars(client)
			default:
				w.library.UseEars(c.ears)
			}
			w.checked(t, 1, c.damaged)
		})
	}
}

// noEars marks the case with nobody to listen.
type noEars struct{ scan.Ears }
