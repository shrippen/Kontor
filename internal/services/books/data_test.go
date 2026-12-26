package books

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"kontor/internal/drivers/audible"
	"kontor/internal/drivers/audnexus"
	"kontor/internal/model"
	"kontor/internal/services/jobs"
	"kontor/internal/testkit"
)

// shop answers for Audible and Audnexus and notes what it was asked.
type shop struct {
	asked []string
	hits  []model.Book
	book  model.Book
	cover []byte
	parts []model.Chapter
	sound time.Duration // of the parts
	extra error         // for cover and chapters
	err   error
	hold  chan struct{}           // an answer waits for it, if not nil
	say   func(asin string) error // instead of err, if not nil
	same  bool                    // it has every ASIN

	front    []byte // of a release of MusicBrainz; nil: the archive has none
	frontErr error
	fronts   []string // what was asked for it
}

func (s *shop) answer(what string) error {
	s.asked = append(s.asked, what)
	if s.hold != nil {
		<-s.hold
	}
	return s.err
}

func (s *shop) Search(_ context.Context, author, title, region string) ([]model.Book, error) {
	return s.hits, s.answer(author + "|" + title + "|" + region)
}

func (s *shop) Book(_ context.Context, asin, region string) (model.Book, error) {
	if s.same {
		s.book.ASIN = asin
	}
	if s.say != nil {
		s.err = s.say(asin)
	}
	return s.book, s.answer(asin + "|" + region)
}

func (s *shop) Amazon(context.Context, string) ([]byte, error) { return s.cover, s.extra }

func (s *shop) Front(_ context.Context, release, group string) ([]byte, error) {
	s.fronts = append(s.fronts, release+"|"+group)
	return s.front, s.frontErr
}

func (s *shop) Chapters(context.Context, string, string) ([]model.Chapter, time.Duration, error) {
	return s.parts, s.sound, s.extra
}

var audibleFog = model.Book{ASIN: "B000000001", Title: "Fog", Subtitle: "A Novel", Authors: []string{"Ann Lee"}, Narrators: []string{"Bob; Ray", "Eve"},
	Series: []model.BookSeries{{Name: "Weather", Part: "2.5"}, {Name: "All"}}, Date: "2021-05-24", Language: "german",
	Description: "It is\tdark.\n\n\n\nVery <b>dark</b>.\u202e", Cover: "https://m.example/f.jpg", Length: time.Hour}

// asking is fog in the inbox with a shop to ask.
func asking(t *testing.T) (intake, *shop) {
	t.Helper()
	w := newIntake(t)
	w.fog(t)
	w.pass(t)
	answers := &shop{hits: []model.Book{audibleFog, {Title: "no number"}}, book: audibleFog, cover: testkit.Cover(t)}
	w.in.Asks, w.in.Audible, w.in.Audnexus, w.in.Covers = jobs.New(), answers, answers, answers
	for _, lib := range w.shelves {
		lib.Shop = "uk"
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { w.in.Asks.Serve(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	for !w.in.Asks.Serving() {
		time.Sleep(time.Millisecond)
	}
	return w, answers
}

func (w intake) answered(t *testing.T) Arrival {
	t.Helper()
	for {
		if found := w.arrival(t, fogFolder); !found.Asking {
			return found
		}
		time.Sleep(time.Millisecond)
	}
}

func fieldsPreset(choices []Choice) string {
	var out []string
	for _, c := range choices {
		out = append(out, fmt.Sprintf("%s:%v", c.Field, c.Preset))
	}
	return strings.Join(out, " ")
}

// asked asks for the book with this ASIN and returns what came of it.
func (w intake) asked(t *testing.T, draft model.Book, asin string) Arrival {
	t.Helper()
	if err := w.AskBook(fogFolder, typed(draft), asin); err != nil {
		t.Fatal(err)
	}
	return w.answered(t)
}

// searched is asked for a search.
func (w intake) searched(t *testing.T, draft model.Book) Arrival {
	t.Helper()
	if err := w.AskSearch(fogFolder, typed(draft)); err != nil {
		t.Fatal(err)
	}
	return w.answered(t)
}

// cleanFog is audibleFog as it is kept.
var cleanFog = model.Book{ASIN: "B000000001", Title: "Fog", Subtitle: "A Novel", Authors: []string{"Ann Lee"}, Narrators: []string{"Bob, Ray", "Eve"},
	Series: []model.BookSeries{{Name: "Weather", Part: "2.5"}}, Date: "2021", Language: "german", Description: "It is dark.\n\nVery <b>dark</b>.", Length: time.Hour}

// byHand is fog as the owner enters it.
var byHand = model.Book{Title: "Fog", Authors: []string{"A. Lee", "Cy"}, Language: "deutsch"}

// What the owner typed is asked for and kept, and only a hit that can be
// chosen is shown.
func TestAudibleSearch(t *testing.T) {
	w, answers := asking(t)
	found := w.searched(t, byHand)
	if !slices.Equal(answers.asked, []string{"A. Lee|Fog|uk"}) || found.Draft == nil || found.Draft.Language != "deutsch" {
		t.Errorf("asked %q, draft %+v", answers.asked, found.Draft)
	}
	want := &model.BookSearch{Author: "A. Lee", Title: "Fog", Books: []model.BookHit{{Book: cleanFog}}}
	if !reflect.DeepEqual(found.Search, want) || found.Choices() != nil {
		t.Errorf("search %+v", found.Search)
	}
}

// What the owner changed himself is not marked, and what he changes in the
// same go as he takes the rest stays.
func TestAudibleTake(t *testing.T) {
	w, answers := asking(t)
	found := w.asked(t, byHand, cleanFog.ASIN)
	want := cleanFog
	want.Cover = pictureSum(answers.cover)
	if found.Offer == nil || !reflect.DeepEqual(found.Offer.Book, want) {
		t.Fatalf("offer %+v", found.Offer)
	}
	if got := fieldsPreset(found.Choices()); got != "authors:false narrators:true series:true year:true asin:true language:false about:true" {
		t.Error(got)
	}

	edits := Edits{FieldYear: "1999"}
	if _, err := w.Take(fogFolder, edits, Picks{ID: "B000000002"}); !errors.Is(err, ErrOffer) {
		t.Errorf("another book: %v", err)
	}
	picks := picked(cleanFog.ASIN, "narrators", "series", "year", "asin", "authors", "nonsense")
	picks.Seen = w.arrival(t, fogFolder).Seen()
	if _, err := w.Take(fogFolder, edits, picks); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Take(fogFolder, edits, picked(cleanFog.ASIN)); !errors.Is(err, ErrOffer) {
		t.Errorf("twice: %v", err)
	}
	found = w.arrival(t, fogFolder)
	taken := model.Book{ASIN: cleanFog.ASIN, Title: "Fog", Authors: cleanFog.Authors, Narrators: cleanFog.Narrators, Series: cleanFog.Series, Date: "1999", Language: "deutsch", Length: found.Length}
	if !reflect.DeepEqual(*found.Draft, taken) || found.Offer != nil {
		t.Errorf("draft %+v, offer %v", *found.Draft, found.Offer)
	}

	// It was the wrong hit: what came from it is not the owner's own.
	answers.book.Narrators, answers.book.ASIN = []string{"Di"}, "B000000009"
	if got := fieldsPreset(w.asked(t, taken, "B000000009").Choices()); got != "narrators:true year:false asin:true language:false about:true" {
		t.Error(got)
	}
}

// Asking again changes nothing that was entered: the preview stays unless a
// field changed.
func TestAudibleKeepsPreview(t *testing.T) {
	w, _ := asking(t)
	fog := w.planned(t, fogFolder, fogBook)
	if err := w.AskSearch(fogFolder, typed(fogBook)); err != nil {
		t.Fatal(err)
	}
	if found := w.answered(t); found.Plan != fog.Plan {
		t.Error("the preview is gone")
	}
	other := fogBook
	other.Title = "Sea"
	if err := w.AskSearch(fogFolder, typed(other)); err != nil {
		t.Fatal(err)
	}
	if found := w.answered(t); found.Change != nil || found.Wanted().Title != "Sea" {
		t.Error("the preview of other fields stands")
	}
}

// Each failure has a reason of its own, and the fields can be changed after it.
func TestAudibleFails(t *testing.T) {
	w, answers := asking(t)
	for want, err := range map[Reason]error{
		reasonBusy:    fmt.Errorf("x: %w", audible.ErrBusy),
		reasonAnswer:  audible.ErrAnswer,
		reasonUnknown: audnexus.ErrUnknown,
		reasonAway:    context.DeadlineExceeded,
	} {
		answers.err = err
		if found := w.asked(t, fogBook, fogBook.ASIN); found.Unasked != want || found.Offer != nil || found.Failed != nil {
			t.Errorf("%v: %q, offer %v, %v", err, found.Unasked, found.Offer, found.Failed)
		}
		w.planned(t, fogFolder, fogBook)
	}

	// Another book than the one asked for is no answer; nothing found is one.
	answers.err, answers.hits = nil, nil
	if found := w.asked(t, fogBook, "B000000002"); found.Unasked != reasonAnswer || found.Offer != nil {
		t.Errorf("%q, offer %v", found.Unasked, found.Offer)
	}
	if found := w.searched(t, fogBook); found.Unasked != "" || found.Search == nil || len(found.Search.Books) != 0 {
		t.Errorf("%q, %+v", found.Unasked, found.Search)
	}
}

// What cannot be asked is kept all the same.
func TestAudibleNotAsked(t *testing.T) {
	w, answers := asking(t)
	entered := model.Book{Language: "french", ASIN: "B00"}
	if err := w.AskSearch(fogFolder, typed(entered)); !errors.Is(err, ErrNoWords) {
		t.Error(err)
	}
	if err := w.AskBook(fogFolder, typed(entered), entered.ASIN); !errors.Is(err, ErrASIN) {
		t.Error(err)
	}
	if found := w.arrival(t, fogFolder); found.Wanted().Language != "french" || answers.asked != nil {
		t.Errorf("%+v, asked %q", found.Wanted(), answers.asked)
	}
}

// While Audible thinks, a pass reads the changed folder, then the folder goes:
// the answer brings neither the old files nor the book back.
func TestAudibleMeanwhile(t *testing.T) {
	w, answers := asking(t)
	answers.hold = make(chan struct{})
	if err := w.AskSearch(fogFolder, typed(fogBook)); err != nil {
		t.Fatal(err)
	}
	if err := w.AskSearch(fogFolder, typed(fogBook)); !errors.Is(err, ErrNotNow) {
		t.Errorf("twice at once: %v", err)
	}
	testkit.Audio(t, w.path(fogFolder+"/CD3/1.mp3"), nil)
	w.pass(t)
	answers.hold <- struct{}{}
	if found := w.answered(t); found.Audio != 4 || found.Search == nil || found.Draft == nil {
		t.Errorf("%d files, search %v, draft %v", found.Audio, found.Search, found.Draft)
	}

	if err := w.AskBook(fogFolder, typed(fogBook), fogBook.ASIN); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(w.path(fogFolder)); err != nil {
		t.Fatal(err)
	}
	w.pass(t)
	answers.hold <- struct{}{}
	for w.in.Asks.Busy(askAudible, fogFolder) {
		time.Sleep(time.Millisecond)
	}
	if err := w.in.Asks.Err(askAudible, fogFolder); err != nil || w.rows(t) != 0 {
		t.Errorf("%v, %d rows", err, w.rows(t))
	}
}

// Another book is joined, or this one: the first does not hold up the
// question, the second refuses it.
func TestAudibleBesideJoining(t *testing.T) {
	w, _ := asking(t)
	const sea = "auto/Audiobooks/Sea"
	testkit.Audio(t, w.path(sea+"/1.mp3"), nil)
	w.pass(t)
	started, end := make(chan struct{}), make(chan struct{})
	w.joiner.do = func(_ context.Context, to string) error {
		close(started)
		<-end
		testkit.Audio(t, to, nil)
		return nil
	}
	if err := w.AskPreview(sea, typed(fogBook)); err != nil {
		t.Fatal(err)
	}
	<-started
	if err := w.AskSearch(fogFolder, typed(fogBook)); err != nil {
		t.Fatal(err)
	}
	if w.answered(t).Search == nil {
		t.Error("no answer")
	}
	if err := w.AskSearch(sea, typed(fogBook)); !errors.Is(err, ErrNotNow) {
		t.Errorf("while its preview is made: %v", err)
	}
	close(end)
	w.idle(t)
}

func TestCleanBook(t *testing.T) {
	long := strings.Repeat("ü", maxText+5)
	var many []string // more than are kept, each second blank
	for i := range 2 * maxList {
		many = append(many, strings.Repeat("a", i%2*i))
	}
	got := cleanBook(model.Book{ASIN: "b000000001", Title: " A\r\nB\x00\xff ", Authors: many, Date: "soon",
		Series: []model.BookSeries{{Name: " ", Part: "1"}}, Description: long, Length: -time.Hour})
	if got.ASIN != "B000000001" || got.Title != "A B" || len(got.Authors) != maxList/2 || got.Date != "" || got.Series != nil || got.Length != 0 {
		t.Errorf("%+v", got.Authors)
		t.Errorf("%q %q %q %v %v", got.ASIN, got.Title, got.Date, got.Series, got.Length)
	}
	if n := len([]rune(got.Description)); n != maxText || len([]rune(line(long))) != maxLine {
		t.Errorf("%d characters", n)
	}
}

// What only a program sees goes, without parting the word it is in; what a
// script or an emoji is written with stays.
func TestCleanInvisible(t *testing.T) {
	for in, want := range map[string]string{
		"\ufeffNe\u200bbel\u00adnacht\u2060":                     "Nebelnacht",
		"Fog\u202e \u200b (1)":                                   "Fog (1)",
		"\u200b\u200d":                                           "",
		"\u0646\u0645\u06cc\u200c\u062e\u0648\u0627\u0647\u0645": "\u0646\u0645\u06cc\u200c\u062e\u0648\u0627\u0647\u0645",
		"\U0001f469\u200d\U0001f680":                             "\U0001f469\u200d\U0001f680",
		"\u0601\u0661":                                           "\u0601\u0661",
		"a\u180eb":                                               "a\u180eb",
		// The flag of England is a black flag and tags; a tag elsewhere goes.
		"\U0001f3f4\U000e0067\U000e0062\U000e0065\U000e006e\U000e0067\U000e007f": "\U0001f3f4\U000e0067\U000e0062\U000e0065\U000e006e\U000e0067\U000e007f",
		"a\U000e0067b\U000e007f":         "ab",
		"\U0001f3f4\U000e007f\U000e0067": "\U0001f3f4\U000e007f",
	} {
		if got := cleanBook(model.Book{Title: in, Description: in}); got.Title != want || got.Description != want {
			t.Errorf("%+q: %+q, %+q", in, got.Title, got.Description)
		}
	}
}

// Kontor's own database fails: that is not Audible's doing.
func TestAudibleNotKept(t *testing.T) {
	w, _ := asking(t)
	if _, err := w.db.Exec("CREATE TRIGGER full BEFORE UPDATE ON waiting_books WHEN new.search <> old.search BEGIN SELECT RAISE(ABORT, 'disk full'); END"); err != nil {
		t.Fatal(err)
	}
	if found := w.searched(t, fogBook); found.Unasked != "own" {
		t.Errorf("%q", found.Unasked)
	}
}
