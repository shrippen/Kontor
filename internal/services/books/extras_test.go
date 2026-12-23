package books

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"kontor/internal/drivers/audible"
	"kontor/internal/drivers/audnexus"
	"kontor/internal/model"
	"kontor/internal/testkit"
)

// covers counts the pictures kept.
func (w intake) covers(t *testing.T) int {
	t.Helper()
	var n int
	if err := w.db.QueryRow("SELECT count(*) FROM waiting_covers").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (w intake) take(t *testing.T, asin string, fields ...BookField) Arrival {
	t.Helper()
	if err := w.Take(fogFolder, typed(fogBook), asin, fields); err != nil {
		t.Fatal(err)
	}
	return w.arrival(t, fogFolder)
}

// The cover of Audible is offered beside the own one. Taken, it becomes the
// cover file, the own goes to the trash with the rest, and no copy is left.
func TestAudibleCover(t *testing.T) {
	w, answers := asking(t)
	answers.cover = append(testkit.Cover(t), "another"...)
	found := w.asked(t, fogBook, cleanFog.ASIN)
	if c := found.CoverChoice(); c == nil || c.Preset || w.covers(t) != 1 {
		t.Fatalf("beside its own: %+v, %d kept", c, w.covers(t))
	}
	if found = w.take(t, cleanFog.ASIN); found.Wanted().Cover != "" || w.covers(t) != 0 {
		t.Errorf("not taken: %q, %d kept", found.Wanted().Cover, w.covers(t))
	}

	w.asked(t, fogBook, cleanFog.ASIN)
	w.take(t, cleanFog.ASIN, FieldCover)
	// A search and another book do not cost him what he took.
	answers.book.ASIN, answers.book.Cover = "B000000002", "https://m.example/other.jpg"
	draft := w.arrival(t, fogFolder).Wanted()
	w.searched(t, draft)
	found = w.asked(t, draft, "B000000002")
	if c := found.CoverChoice(); found.Wanted().Cover != audibleFog.Cover || !c.Preset || w.covers(t) != 2 {
		t.Errorf("%q, %+v, %d kept", found.Wanted().Cover, c, w.covers(t))
	}

	found = w.planned(t, fogFolder, draft)
	w.stored(t, found)
	var cover, own bool
	for name, sum := range w.tree(t, novels, model.RootLibrary) {
		cover = cover || strings.HasSuffix(name, "/cover.jpg") && sum == fmt.Sprintf("%x", sha256.Sum256(answers.cover))
	}
	for name := range w.tree(t, novels, model.RootTrash) {
		own = own || strings.HasSuffix(name, "Fog/cover.jpg")
	}
	if !cover || !own || w.covers(t) != 0 {
		t.Errorf("Audible's in the library %v, its own in the trash %v, %d kept", cover, own, w.covers(t))
	}
}

// A book without a cover has Audible's marked, until the owner says no.
func TestAudibleCoverMissing(t *testing.T) {
	w, _ := asking(t)
	if err := os.Remove(w.path(fogFolder + "/cover.jpg")); err != nil {
		t.Fatal(err)
	}
	w.pass(t)
	if c := w.asked(t, fogBook, cleanFog.ASIN).CoverChoice(); c == nil || !c.Preset {
		t.Errorf("no cover: %+v", c)
	}
	w.take(t, cleanFog.ASIN)
	if c := w.asked(t, fogBook, cleanFog.ASIN).CoverChoice(); c == nil || c.Preset {
		t.Errorf("refused before: %+v", c)
	}

	found := w.take(t, cleanFog.ASIN, FieldCover)
	if err := w.TakeOwn(fogFolder, typed(found.Wanted()), FieldCover); err != nil || w.arrival(t, fogFolder).Wanted().Cover != "" || w.covers(t) != 0 {
		t.Errorf("%v, %d kept", err, w.covers(t))
	}
}

// Without cover and chapters all else is there, with the reasons.
func TestAudibleExtrasFail(t *testing.T) {
	w, answers := asking(t)
	for err, want := range map[error][2]string{
		audible.ErrBusy:          {"busy", "busy"},
		audible.ErrPicture:       {"picture", "picture"},
		audnexus.ErrUnknown:      {"unknown", ""}, // no chapters there is no failure
		context.DeadlineExceeded: {"away", "away"},
	} {
		answers.extra = err
		found := w.asked(t, fogBook, cleanFog.ASIN)
		if o := found.Offer; o == nil || o.Title != "Fog" || o.NoCover != want[0] || o.NoChapters != want[1] || o.Cover != "" || found.Unasked != "" {
			t.Errorf("%v: %+v", err, o)
		}
	}
	answers.extra, answers.cover = nil, answers.cover[:200]
	if o := w.asked(t, fogBook, cleanFog.ASIN).Offer; o.NoCover != "picture" || w.covers(t) != 0 {
		t.Errorf("a broken picture: %+v", o)
	}
}

// Chapters of Audible are offered for sound of the same length alone, and
// make another m4b; the own ones make the first again.
func TestAudibleChapters(t *testing.T) {
	w, answers := asking(t)
	answers.parts = []model.Chapter{{Title: "Dawn"}, {Start: time.Second, Title: "Dusk\n"}}
	length := w.arrival(t, fogFolder).Length
	answers.sound = length + chaptersOff + time.Millisecond
	if found := w.asked(t, fogBook, cleanFog.ASIN); found.ChapterChoice() != nil || found.Offer.Chapters == nil {
		t.Error("offered for another length")
	}
	w.take(t, cleanFog.ASIN, FieldChapters)
	own := w.planned(t, fogFolder, fogBook)

	answers.sound = length + chaptersOff
	if c := w.asked(t, fogBook, cleanFog.ASIN).ChapterChoice(); c == nil || c.Preset {
		t.Fatalf("%+v", c)
	}
	w.take(t, cleanFog.ASIN, FieldChapters)
	theirs := w.planned(t, fogFolder, fogBook)
	want := []model.Chapter{{Title: "Dawn"}, {Start: time.Second, Title: "Dusk"}}
	if theirs.Work == own.Work || len(w.joiner.calls) != 2 || !slices.Equal(w.joiner.chapters, want) {
		t.Errorf("joined %d times, with %v", len(w.joiner.calls), w.joiner.chapters)
	}
	if err := w.TakeOwn(fogFolder, typed(fogBook), FieldChapters); err != nil {
		t.Fatal(err)
	}
	if again := w.planned(t, fogFolder, fogBook); again.Work != own.Work || again.Chosen != nil {
		t.Errorf("%s, not %s", again.Work, own.Work)
	}

	// Another file comes: the chapters taken are for less sound.
	w.asked(t, fogBook, cleanFog.ASIN)
	w.take(t, cleanFog.ASIN, FieldChapters)
	for _, name := range []string{"1", "2", "3", "4", "5"} {
		testkit.Audio(t, w.path(fogFolder+"/CD3/"+name+".mp3"), nil)
	}
	w.pass(t)
	if err := w.AskPreview(fogFolder, typed(fogBook)); err != nil {
		t.Fatal(err)
	}
	w.idle(t)
	if found := w.arrival(t, fogFolder); !errors.Is(found.Failed, errChapters) {
		t.Errorf("%v", found.Failed)
	}
}

func TestCleanChapters(t *testing.T) {
	for name, bad := range map[string][]model.Chapter{
		"none":         nil,
		"a late start": {{Start: 1, Title: "a"}},
		"two at once":  {{Title: "a"}, {Title: "b"}},
		"no title":     {{Title: " \n"}},
		"no end":       slices.Repeat([]model.Chapter{{Title: "a"}}, maxChapters+1),
	} {
		if got := cleanChapters(bad, time.Hour); got != nil {
			t.Errorf("%s: %v", name, got)
		}
	}
}
