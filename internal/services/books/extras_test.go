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
	"kontor/internal/drivers/coverart"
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

func pictureSum(picture []byte) string { return fmt.Sprintf("%x", sha256.Sum256(picture)) }

// picked takes these fields of an offer from Audible.
func picked(asin string, fields ...BookField) Picks {
	out := Picks{ID: asin, From: map[BookField]Source{}, Newer: func(BookField, string) bool { return false }}
	for _, f := range fields {
		out.From[f] = sourceAudible
	}
	return out
}

// take is the choice on a page just opened: what is not named is his own.
func (w intake) take(t *testing.T, asin string, fields ...BookField) Arrival {
	t.Helper()
	found, picks := w.arrival(t, fogFolder), picked(asin, fields...)
	picks.Seen = found.Seen()
	for field, choice := range map[BookField]*Extra{fieldCover: found.CoverChoice(), fieldChapters: found.ChapterChoice()} {
		if _, named := picks.From[field]; choice != nil && !named {
			picks.From[field] = sourceOwn
		}
	}
	if _, err := w.Take(fogFolder, typed(fogBook), picks); err != nil {
		t.Fatal(err)
	}
	return w.arrival(t, fogFolder)
}

// The cover of Audible is offered beside the own one, and only pictures of the
// offer and the draft are kept.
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
	w.take(t, cleanFog.ASIN, fieldCover)
	// A search and another book do not cost him what he took.
	first := pictureSum(answers.cover)
	answers.book.ASIN, answers.cover = "B000000002", testkit.Cover(t)
	draft := w.arrival(t, fogFolder).Wanted()
	w.searched(t, draft)
	found = w.asked(t, draft, "B000000002")
	if c := found.CoverChoice(); found.Wanted().Cover != first || !c.Preset || w.covers(t) != 2 {
		t.Errorf("%q, %+v, %d kept", found.Wanted().Cover, c, w.covers(t))
	}

}

// Taken, it is the cover file; the own one goes to the trash with the rest.
func TestAudibleCoverStored(t *testing.T) {
	w, answers := asking(t)
	answers.cover = append(testkit.Cover(t), "another"...)
	w.asked(t, fogBook, cleanFog.ASIN)
	w.stored(t, w.planned(t, fogFolder, w.take(t, cleanFog.ASIN, fieldCover).Wanted()))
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

// An old page chooses among covers and chapters that are no longer there:
// nothing is taken, the rest typed is kept. What a page did not offer stays.
func TestAudibleOldPage(t *testing.T) {
	w, answers := asking(t)
	old := picked(cleanFog.ASIN, fieldCover)
	old.Seen = w.asked(t, fogBook, cleanFog.ASIN).Seen()
	for name, change := range map[string]func(){
		"another picture": func() {
			answers.cover = append(answers.cover, '2') // at the same address
			w.asked(t, fogBook, cleanFog.ASIN)
		},
		"other files": func() {
			if err := os.Remove(w.path(fogFolder + "/cover.jpg")); err != nil {
				t.Fatal(err)
			}
			w.pass(t)
		},
	} {
		change()
		_, err := w.Take(fogFolder, Edits{FieldLanguage: name}, old)
		if found := w.arrival(t, fogFolder); !errors.Is(err, ErrSeen) || found.Offer == nil || found.Wanted().Cover != "" || found.Wanted().Language != name {
			t.Errorf("%s: %v, %+v", name, err, found.Wanted())
		}
	}

	w.take(t, cleanFog.ASIN, fieldCover)
	kept := w.arrival(t, fogFolder).Wanted().Cover
	answers.extra = audible.ErrBusy
	w.asked(t, fogBook, cleanFog.ASIN)
	if found := w.take(t, cleanFog.ASIN, FieldYear); kept == "" || found.Wanted().Cover != kept || w.covers(t) != 1 {
		t.Errorf("%q became %q, %d kept", kept, found.Wanted().Cover, w.covers(t))
	}
}

// Other chapters chosen while the files are joined: that preview is not theirs.
func TestAudibleChaptersMeanwhile(t *testing.T) {
	w, answers := asking(t)
	answers.parts, answers.sound = []model.Chapter{{Title: "Dawn"}}, w.arrival(t, fogFolder).Length
	w.asked(t, fogBook, cleanFog.ASIN)
	picks := picked(cleanFog.ASIN, fieldChapters)
	picks.Seen = w.arrival(t, fogFolder).Seen()
	w.joiner.do = func(_ context.Context, to string) error {
		if _, err := w.Take(fogFolder, nil, picks); !errors.Is(err, ErrNotNow) {
			t.Errorf("while a preview is made: %v", err)
		}
		testkit.Audio(t, to, nil)
		return nil
	}
	if found := w.planned(t, fogFolder, fogBook); found.Chosen != nil || found.Offer == nil {
		t.Errorf("%+v", found.Chosen)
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

	found := w.take(t, cleanFog.ASIN, fieldCover)
	if err := w.TakeOwn(fogFolder, typed(found.Wanted()), found.Seen(), fieldCover); err != nil || w.arrival(t, fogFolder).Wanted().Cover != "" || w.covers(t) != 0 {
		t.Errorf("%v, %d kept", err, w.covers(t))
	}
}

// Without cover and chapters all else is there, with the reasons.
func TestAudibleExtrasFail(t *testing.T) {
	w, answers := asking(t)
	for err, want := range map[error][2]string{
		audible.ErrBusy:          {"busy", "busy"},
		coverart.ErrPicture:      {"picture", "picture"},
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
	w.take(t, cleanFog.ASIN, fieldChapters)
	own := w.planned(t, fogFolder, fogBook)

	answers.sound = length + chaptersOff
	if c := w.asked(t, fogBook, cleanFog.ASIN).ChapterChoice(); c == nil || c.Preset {
		t.Fatalf("%+v", c)
	}
	w.take(t, cleanFog.ASIN, fieldChapters)
	theirs := w.planned(t, fogFolder, fogBook)
	want := []model.Chapter{{Title: "Dawn"}, {Start: time.Second, Title: "Dusk"}}
	if theirs.Work == own.Work || len(w.joiner.calls) != 2 || !slices.Equal(w.joiner.chapters, want) {
		t.Errorf("joined %d times, with %v", len(w.joiner.calls), w.joiner.chapters)
	}
	if err := w.TakeOwn(fogFolder, typed(fogBook), theirs.Seen(), fieldChapters); err != nil {
		t.Fatal(err)
	}
	if again := w.planned(t, fogFolder, fogBook); again.Work != own.Work || again.Chosen != nil {
		t.Errorf("%s, not %s", again.Work, own.Work)
	}

	// Another file comes: the chapters taken are for less sound.
	w.asked(t, fogBook, cleanFog.ASIN)
	w.take(t, cleanFog.ASIN, fieldChapters)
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

// The length of each mp3 counts the silence its encoder added, so the files
// may last that much longer than the sound of Audible (#259).
func TestChaptersPadding(t *testing.T) {
	w, answers := asking(t)
	answers.parts = []model.Chapter{{Title: "Dawn"}}
	book := w.arrival(t, fogFolder)
	least := book.Length - chaptersOff - time.Duration(book.Audio)*mp3Padding

	answers.sound = least
	if found := w.asked(t, fogBook, cleanFog.ASIN); found.ChapterChoice() == nil {
		t.Error("not offered for the silence of the encoder")
	}
	answers.sound = least - time.Millisecond
	if found := w.asked(t, fogBook, cleanFog.ASIN); found.ChapterChoice() != nil {
		t.Error("offered for more than the encoder adds")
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

// Chapters that fit in no m4b are told, not left out in silence.
func TestAudibleChaptersOdd(t *testing.T) {
	w, answers := asking(t)
	answers.parts, answers.sound = []model.Chapter{{Title: "Dawn"}, {Start: time.Second}}, w.arrival(t, fogFolder).Length
	if o := w.asked(t, fogBook, cleanFog.ASIN).Offer; o.Chapters != nil || o.NoChapters == "" {
		t.Errorf("%+v, why: %q", o.Chapters, o.NoChapters)
	}
	answers.parts = nil
	if o := w.asked(t, fogBook, cleanFog.ASIN).Offer; o.NoChapters != "" {
		t.Errorf("none at all: %q", o.NoChapters)
	}
}

// An old page does not take chapters back that another window chose since.
func TestAudibleOwnChapters(t *testing.T) {
	w, answers := asking(t)
	answers.parts, answers.sound = []model.Chapter{{Title: "Dawn"}}, w.arrival(t, fogFolder).Length
	w.asked(t, fogBook, cleanFog.ASIN)
	old := w.take(t, cleanFog.ASIN, fieldChapters)
	answers.parts = []model.Chapter{{Title: "Dusk"}}
	w.asked(t, fogBook, cleanFog.ASIN)
	w.take(t, cleanFog.ASIN, fieldChapters)
	err := w.TakeOwn(fogFolder, nil, old.Seen(), fieldChapters)
	if now := w.arrival(t, fogFolder); !errors.Is(err, ErrSeen) || now.Chosen == nil || now.Chosen.Chapters[0].Title != "Dusk" {
		t.Errorf("%v, %+v", err, now.Chosen)
	}
}
