package books

import (
	"testing"

	"kontor/internal/model"
	"kontor/internal/testkit"
)

// A pipe with the name of a track or of a cover: the book says so, no pass
// waits for it, and the other books go on.
func TestPassMediaPipe(t *testing.T) {
	const folder = "auto/Audiobooks/C"
	for _, name := range []string{"CD2/02.mp3", "cover.jpg", "metadata.json"} {
		w := newIntake(t)
		w.fog(t)
		testkit.Audio(t, w.path(folder+"/1.mp3"), nil)
		testkit.Pipe(t, w.path(folder+"/"+name))
		testkit.Within(t, func() { w.pass(t) })
		w.flawed(t, folder, model.BookUnread)
		if n := w.rows(t); n != 2 {
			t.Errorf("%s: %d rows", name, n)
		}
	}
}
