package scan

import (
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"

	"kontor/internal/model"
)

// A disk that fails within an Ogg page is no missing end.
func TestOggPageReadError(t *testing.T) {
	broken := errors.New("input/output error")
	head := "OggS" + strings.Repeat("\x00", oggHead-5) + "\x01" // one part
	for name, read := range map[string]string{"head": head[:10], "list": head, "sound": head + "\x09" + "abc"} {
		for _, want := range []error{broken, io.ErrUnexpectedEOF} {
			in := io.Reader(strings.NewReader(read))
			if want == broken {
				in = io.MultiReader(in, iotest.ErrReader(broken))
			}
			if _, err := oggPage(in, make([]byte, 1<<10)); !errors.Is(err, want) {
				t.Errorf("%s: %v, want %v", name, err, want)
			}
		}
	}
}

// A page that goes on is found wherever the reads part it.
func TestOggRest(t *testing.T) {
	for at := oggChunk - 5; at < oggChunk+5; at++ {
		for tail, want := range map[string]model.Damage{"OggS": model.Holed, "Ogg-": model.Whole} {
			in := strings.NewReader(strings.Repeat("\x00", at) + tail + "\x00")
			if got, err := oggRest(in, 1, 0); err != nil || got != want {
				t.Errorf("%q at %d: %q, %v", tail, at, got, err)
			}
		}
	}
}

// A window over few bytes takes no more than those.
func TestWindowSmall(t *testing.T) {
	if got := cap(newWindow(strings.NewReader("abc"), 3).buf); got > 64 {
		t.Errorf("%d bytes for 3", got)
	}
}
