package books

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"testing"

	"kontor/internal/drivers/ffmpeg"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/testkit"
)

// deaf fails to listen.
type deaf struct{}

func (deaf) EndLevel(context.Context, string) (float64, error) { return 0, errors.New("no") }

// headLeft is how much more to take off a testkit.Broken, so that hardly more
// than the head of its last frame is left: ffmpeg complains of that one.
const headLeft = 312

// A file that lacks only its last moment does not keep a book out; the change
// names it. One that is cut does, and one nobody can listen to counts as cut.
func TestFrayedBook(t *testing.T) {
	hears, err := ffmpeg.New(ffmpeg.Program)
	if err != nil {
		t.Skip(err)
	}
	for name, c := range map[string]struct {
		end  testkit.Ending
		ears scan.Ears
		want error
	}{
		"faded":       {testkit.Faded, hears, nil},
		"loud":        {testkit.Loud, hears, errDamaged},
		"nobody":      {testkit.Faded, nil, errDamaged},
		"cannot hear": {testkit.Faded, deaf{}, errDamaged},
	} {
		t.Run(name, func(t *testing.T) {
			w := newIntake(t)
			w.in.Ears = c.ears
			w.fog(t)
			w.in.Joiner = hears
			file := w.path(fogFolder + "/CD2/1.mp3")
			testkit.Broken(t, file, c.end)
			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			write(t, file, string(data[:len(data)-headLeft]))
			w.pass(t)
			if err := w.AskPreview(fogFolder, typed(fogBook)); err != nil {
				t.Fatal(err)
			}
			w.idle(t)

			found := w.arrival(t, fogFolder)
			if !errors.Is(found.Failed, c.want) {
				t.Fatalf("failed with %v, want %v", found.Failed, c.want)
			}
			if c.want != nil {
				return
			}
			if want := []model.Doubt{{Kind: model.DoubtFrayed, Name: "CD2/1.mp3"}}; found.Change == nil || !slices.Equal(found.Change.Doubts, want) {
				t.Fatalf("preview %+v, want the doubts %v", found.Change, want)
			}
			w.stored(t, found)
		})
	}
}

// What the joining refuses of a book with such a file is damage: no other try
// helps. Without one it may be over later.
func TestFrayedRefused(t *testing.T) {
	hears, err := ffmpeg.New(ffmpeg.Program)
	if err != nil {
		t.Skip(err)
	}
	refuse := func(context.Context, string) error { return fmt.Errorf("1.mp3: %w", ffmpeg.ErrDecode) }
	for name, damaged := range map[string]bool{"frayed": true, "whole": false} {
		t.Run(name, func(t *testing.T) {
			w := newIntake(t)
			w.in.Ears, w.joiner.do = hears, refuse
			w.fog(t)
			if damaged {
				testkit.Broken(t, w.path(fogFolder+"/CD2/1.mp3"), testkit.Faded)
			}
			w.pass(t)
			if err := w.AskPreview(fogFolder, typed(fogBook)); err != nil {
				t.Fatal(err)
			}
			w.idle(t)
			if got := w.arrival(t, fogFolder).Failed; !errors.Is(got, ffmpeg.ErrDecode) || errors.Is(got, errDamaged) != damaged {
				t.Errorf("failed with %v", got)
			}
		})
	}
}
