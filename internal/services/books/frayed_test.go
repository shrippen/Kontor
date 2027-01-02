package books

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"syscall"
	"testing"

	"go.senan.xyz/taglib"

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
		"cannot hear": {testkit.Faded, deaf{}, errFrayed},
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

// What the joining refuses of a book with such a file may be damage, or a share
// that was away, and so may an end that cannot be heard: Kontor tries it three times, a longer pause between each, and
// then calls it damaged. Without such a file it goes on, as after any failure.
func TestFrayedRefused(t *testing.T) {
	hears, err := ffmpeg.New(ffmpeg.Program)
	if err != nil {
		t.Skip(err)
	}
	for name, c := range map[string]struct {
		frayed bool
		ears   scan.Ears
		amid   error // what the second try fails with, if not the same
		held   []model.BookHeld
	}{
		"frayed":     {true, hears, nil, []model.BookHeld{model.HeldRetry, model.HeldRetry, model.HeldFailed, model.HeldFailed}},
		"in a row":   {true, hears, syscall.EIO, []model.BookHeld{model.HeldRetry, model.HeldRetry, model.HeldRetry, model.HeldRetry, model.HeldFailed}},
		"not at all": {false, hears, nil, []model.BookHeld{model.HeldRetry, model.HeldRetry, model.HeldRetry, model.HeldRetry}},
		"unheard":    {true, deaf{}, nil, []model.BookHeld{model.HeldRetry, model.HeldRetry, model.HeldFailed, model.HeldFailed}},
	} {
		t.Run(name, func(t *testing.T) {
			w, _ := newAuto(t)
			w.in.Ears = c.ears
			w.joiner.do = func(context.Context, string) error {
				if c.amid != nil && len(w.joiner.calls) == 2 {
					return c.amid
				}
				return fmt.Errorf("1.mp3: %w", ffmpeg.ErrDecode)
			}
			testkit.Audio(t, w.path(fogFolder+"/1.mp3"), sureTags())
			if c.frayed {
				testkit.Broken(t, w.path(fogFolder+"/1.mp3"), testkit.Faded)
				must(t, taglib.WriteTags(w.path(fogFolder+"/1.mp3"), sureTags(), 0))
			}

			for i, want := range c.held {
				w.watched(t)
				book := w.arrival(t, fogFolder)
				if book.Held() != want {
					t.Fatalf("after try %d: held %q, want %q: %+v", i+1, book.Held(), want, noted(book.WaitingBook).Try)
				}
				if damaged := strings.HasPrefix(noted(book.WaitingBook).Try.Flaw, errDamaged.Error()); damaged != (want == model.HeldFailed) {
					t.Errorf("after try %d: %s", i+1, noted(book.WaitingBook).Try.Flaw)
				}
				w.waited(t)
			}
			tries := map[string]int{"frayed": 3, "in a row": 5, "not at all": 4, "unheard": 0}[name]
			if len(w.joiner.calls) != tries {
				t.Errorf("joined %d times, want %d", len(w.joiner.calls), tries)
			}
		})
	}
}
