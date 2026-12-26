package books

import (
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/testkit"
)

// Each mp3 sample holds 1 s of sound, and silence its encoder added: the
// length and the chapters leave that out, as the joined m4b does (#259).
func TestLengthWithoutSilence(t *testing.T) {
	w, _ := asking(t)
	const folder, count = "auto/Audiobooks/Long", 60
	for i := range count {
		testkit.Audio(t, w.path(folder+"/"+string([]rune{rune('0' + i/10), rune('0' + i%10)})+".mp3"), model.Tags{model.TagAlbum: {"Long"}})
	}
	w.pass(t)
	book := w.arrival(t, folder)
	if book.Length != count*time.Second {
		t.Errorf("%v of sound", book.Length)
	}
	if last := book.BookEntry.Chapters[count-1].Start; last != (count-1)*time.Second {
		t.Errorf("the last begins at %v", last)
	}
}
