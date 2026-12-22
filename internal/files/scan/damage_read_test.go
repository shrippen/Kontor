package scan

import (
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"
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
