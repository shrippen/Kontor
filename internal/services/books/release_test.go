package books

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/model"
	"kontor/internal/testkit"
)

const releaseID = "11111111-2222-3333-4444-555555555555"

// brainz answers for MusicBrainz and notes what it was asked.
type brainz struct {
	asked    []string
	hits     []model.BookHit
	book     model.Book
	chapters model.BookChapters
	err      error
}

func (b *brainz) SearchBooks(_ context.Context, author, title string) ([]model.BookHit, error) {
	b.asked = append(b.asked, author+"|"+title)
	return b.hits, b.err
}

func (b *brainz) Book(_ context.Context, id string) (model.Book, model.BookChapters, error) {
	b.asked = append(b.asked, id)
	return b.book, b.chapters, b.err
}

var brainzFog = model.Book{Title: "Fog", Authors: []string{"Ann Lee"}, Narrators: []string{"Di\u200b"}, Date: "2004-10-04", Language: "german"}

// brainzed is asking with MusicBrainz beside the shop.
func brainzed(t *testing.T) (intake, *shop, *brainz) {
	t.Helper()
	w, answers := asking(t)
	mb := &brainz{book: brainzFog, hits: []model.BookHit{{Book: brainzFog, ID: releaseID, Country: "DE", Format: "CD + CD", Tracks: 24}, {Book: brainzFog, ID: "no id"}}}
	w.in.MusicBrainz = mb
	return w, answers, mb
}

// released asks MusicBrainz for the release and returns what came of it.
func (w intake) released(t *testing.T, edits Edits) Arrival {
	t.Helper()
	if err := w.AskRelease(fogFolder, edits, releaseID); err != nil {
		t.Fatal(err)
	}
	return w.answered(t)
}

// takeFrom takes these fields of the offer on a page just opened, with nothing typed.
func (w intake) takeFrom(t *testing.T, fields ...BookField) Arrival {
	t.Helper()
	found := w.arrival(t, fogFolder)
	picks := Picks{ID: found.Offer.Key(), Service: found.Offer.Service, Seen: found.Seen(), From: map[BookField]Source{}, Newer: func(BookField, string) bool { return false }}
	for _, f := range fields {
		picks.From[f] = found.Source()
	}
	if _, err := w.Take(fogFolder, nil, picks); err != nil {
		t.Fatal(err)
	}
	return w.arrival(t, fogFolder)
}

func TestReleaseSearch(t *testing.T) {
	w, answers, mb := brainzed(t)
	if err := w.AskReleaseSearch(fogFolder, typed(byHand)); err != nil {
		t.Fatal(err)
	}
	found := w.answered(t)
	if !slices.Equal(mb.asked, []string{"A. Lee|Fog"}) || answers.asked != nil || found.AskedOf != model.FromMusicBrainz {
		t.Errorf("asked %q and %q, of %q", mb.asked, answers.asked, found.AskedOf)
	}
	hit := model.Book{Title: "Fog", Authors: []string{"Ann Lee"}, Narrators: []string{"Di"}, Date: "2004", Language: "german"}
	want := &model.BookSearch{Service: model.FromMusicBrainz, Author: "A. Lee", Title: "Fog",
		Books: []model.BookHit{{Book: hit, ID: releaseID, Country: "DE", Format: "CD + CD", Tracks: 24}}}
	if !reflect.DeepEqual(found.Search, want) {
		t.Errorf("search %+v", found.Search)
	}

	if err := w.AskReleaseSearch(fogFolder, typed(model.Book{})); !errors.Is(err, ErrNoWords) {
		t.Error(err)
	}
}

// What MusicBrainz has not stays, also what was taken from Audible before, and
// that does not count as the owner's own at the next answer of Audible.
func TestReleaseKeeps(t *testing.T) {
	w, answers, _ := brainzed(t)
	must(t, w.AskBook(fogFolder, nil, cleanFog.ASIN))
	w.answered(t)
	before := w.takeFrom(t, FieldASIN, FieldAbout, fieldCover).Wanted()
	if before.ASIN == "" || before.Description == "" || before.Cover == "" {
		t.Fatalf("%+v", before)
	}

	found := w.released(t, nil)
	if found.Offer == nil || found.Offer.Service != model.FromMusicBrainz || found.Offer.Key() != releaseID || found.CoverChoice() != nil {
		t.Fatalf("offer %+v", found.Offer)
	}
	for _, c := range found.Choices() {
		if c.Field == FieldASIN || c.Field == FieldAbout {
			t.Errorf("%s offered", c.Field)
		}
	}
	got := w.takeFrom(t, FieldNarrators, FieldYear, FieldASIN, FieldAbout, fieldCover).Wanted()
	if got.ASIN != before.ASIN || got.Description != before.Description || got.Cover != before.Cover || got.Date != "2004" || !slices.Equal(got.Narrators, []string{"Di"}) {
		t.Errorf("%+v", got)
	}

	answers.book.Description, answers.book.ASIN = "Other.", "B000000009"
	must(t, w.AskBook(fogFolder, nil, "B000000009"))
	seen := 0
	for _, c := range w.answered(t).Choices() {
		if c.Field != FieldAbout && c.Field != FieldASIN {
			continue
		}
		if seen++; !c.Preset {
			t.Errorf("%s counts as typed by the owner", c.Field)
		}
	}
	if seen != 2 {
		t.Errorf("%d of the two fields offered", seen)
	}
}

// An offer of one service never passes as the one of the other.
func TestReleaseOtherService(t *testing.T) {
	w, _, _ := brainzed(t)
	seen := w.released(t, typed(fogBook)).Seen()
	for _, id := range []string{releaseID, cleanFog.ASIN} {
		if _, err := w.Take(fogFolder, typed(fogBook), Picks{ID: id, Seen: seen}); !errors.Is(err, ErrOffer) {
			t.Errorf("%s of Audible: %v", id, err)
		}
	}

	found := w.asked(t, fogBook, cleanFog.ASIN)
	picks := Picks{ID: cleanFog.ASIN, Service: model.FromMusicBrainz, Seen: found.Seen()}
	if _, err := w.Take(fogFolder, typed(fogBook), picks); !errors.Is(err, ErrOffer) {
		t.Errorf("of MusicBrainz: %v", err)
	}
}

// Rows of a version before have neither service nor ID: they are Audible's.
func TestReleaseOldRows(t *testing.T) {
	w, _ := asking(t)
	const book = `{"ASIN":"B000000001","Title":"Fog","Authors":["Ann Lee"]}`
	_, err := w.db.Exec("UPDATE waiting_books SET search = ?, offer = ? WHERE folder = ?",
		`{"Author":"Ann Lee","Title":"Fog","Books":[`+book+`]}`, book, fogFolder)
	must(t, err)

	found := w.arrival(t, fogFolder)
	if hit := found.Search.Books[0]; hit.Key() != "B000000001" || hit.Title != "Fog" || found.Offer.Key() != "B000000001" || found.Offer.Service != model.FromAudible {
		t.Fatalf("search %+v, offer %+v", found.Search, found.Offer)
	}
	if got := w.take(t, "B000000001", FieldAuthors).Wanted(); !slices.Equal(got.Authors, []string{"Ann Lee"}) {
		t.Errorf("%+v", got)
	}
}

// Each failure counts for its service alone.
func TestReleaseFails(t *testing.T) {
	w, answers, mb := brainzed(t)
	for want, err := range map[Reason]error{reasonUnknown: musicbrainz.ErrNotFound, reasonAway: musicbrainz.ErrRefused} {
		mb.err = err
		if found := w.released(t, typed(fogBook)); found.Unasked != want || found.Offer != nil || found.AskedOf != model.FromMusicBrainz {
			t.Errorf("%v: %q of %q", err, found.Unasked, found.AskedOf)
		}
	}

	answers.err = context.DeadlineExceeded
	if found := w.searched(t, fogBook); found.Unasked != reasonAway || found.AskedOf != model.FromAudible {
		t.Errorf("%q of %q", found.Unasked, found.AskedOf)
	}
	mb.err = nil
	if found := w.released(t, typed(fogBook)); found.Unasked != "" || found.Offer == nil {
		t.Errorf("after the other failed: %q", found.Unasked)
	}
}

// A release with nothing but its title offers nothing else.
func TestReleaseEmpty(t *testing.T) {
	w, _, mb := brainzed(t)
	mb.book = model.Book{Title: "Mist"}
	found := w.released(t, typed(fogBook))
	if got := fieldsPreset(found.Choices()); got != "title:true" || found.ChapterChoice() != nil || found.Offer.NoChapters != "" {
		t.Errorf("%s, %+v", got, found.Offer)
	}

	mb.book = model.Book{Title: "\u200b"}
	if found := w.released(t, typed(fogBook)); found.Unasked != reasonAway {
		t.Errorf("no title: %q", found.Unasked)
	}
}

func TestReleaseChapters(t *testing.T) {
	w, _, mb := brainzed(t)
	length := w.arrival(t, fogFolder).Length
	mb.chapters = model.BookChapters{Length: length + chaptersOff + time.Millisecond, Chapters: []model.Chapter{{Title: "Dawn"}, {Start: time.Second, Title: "Dusk\n"}}}
	if found := w.released(t, typed(fogBook)); found.ChapterChoice() != nil || found.Offer.Chapters == nil {
		t.Error("offered for another length")
	}

	mb.chapters.Length = length
	if w.released(t, typed(fogBook)).ChapterChoice() == nil {
		t.Fatal("not offered")
	}
	chosen := w.takeFrom(t, fieldChapters).Chosen
	if chosen == nil || chosen.Service != model.FromMusicBrainz || chosen.Chapters[1].Title != "Dusk" {
		t.Errorf("%+v", chosen)
	}

	mb.chapters.Chapters = []model.Chapter{{Title: "Dawn"}, {Start: time.Second}}
	if o := w.released(t, typed(fogBook)).Offer; o.Chapters != nil || o.NoChapters != string(reasonOdd) {
		t.Errorf("%+v, why %q", o.Chapters, o.NoChapters)
	}
}

// Kontor never asks MusicBrainz by itself, and a search there makes the book
// the owner's.
func TestReleaseNeverByItself(t *testing.T) {
	w := newIntake(t)
	answers := &shop{book: audibleFog}
	answers.book.Length = time.Hour // so that the book waits
	w.sells(t, answers)
	mb := &brainz{}
	w.in.MusicBrainz = mb
	testkit.Audio(t, w.path(fogFolder+"/1.mp3"), sureTags())
	w.watched(t)
	if held := w.arrival(t, fogFolder).Held(); held != model.HeldLength || mb.asked != nil {
		t.Fatalf("%q, asked %q", held, mb.asked)
	}

	must(t, w.AskReleaseSearch(fogFolder, typed(w.arrival(t, fogFolder).Wanted())))
	w.answered(t)
	w.watched(t)
	if held := w.arrival(t, fogFolder).Held(); held != model.HeldOwner || len(mb.asked) != 1 {
		t.Errorf("%q, asked %q", held, mb.asked)
	}
}

// Chapters taken from one service stay when the owner takes from the other
// only, say, the narrators: the page marks them, not the other's.
func TestReleaseKeepsChapters(t *testing.T) {
	for _, first := range []model.BookService{model.FromAudible, model.FromMusicBrainz} {
		t.Run("taken from "+first.Name(), func(t *testing.T) {
			w, answers, mb := brainzed(t)
			length := w.arrival(t, fogFolder).Length
			answers.parts, answers.sound = []model.Chapter{{Title: "Audible's"}}, length
			mb.chapters = model.BookChapters{Length: length, Chapters: []model.Chapter{{Title: "MusicBrainz's"}}}

			ask := func(service model.BookService) Arrival {
				if service == model.FromMusicBrainz {
					return w.released(t, nil)
				}
				must(t, w.AskBook(fogFolder, nil, cleanFog.ASIN))
				return w.answered(t)
			}
			other := model.FromMusicBrainz
			if first == other {
				other = model.FromAudible
			}

			ask(first)
			chosen := w.takeFrom(t, fieldChapters).Chosen
			before := w.planned(t, fogFolder, fogBook)

			// The chapters as the page marks them, and nothing else.
			marked := func() Arrival {
				found := ask(other)
				c := found.ChapterChoice()
				if c == nil || c.Preset {
					t.Errorf("chapters of %s: %+v", other.Name(), c)
				}
				return found
			}
			keep := func(found Arrival, fields ...BookField) Arrival {
				picks := Picks{ID: found.Offer.Key(), Service: found.Offer.Service, Seen: found.Seen(), Newer: func(BookField, string) bool { return false },
					From: map[BookField]Source{fieldChapters: sourceKept}}
				if c := found.ChapterChoice(); c != nil && c.Preset {
					picks.From[fieldChapters] = found.Source()
				}
				for _, f := range fields {
					picks.From[f] = found.Source()
				}
				_, err := w.Take(fogFolder, nil, picks)
				must(t, err)
				return w.arrival(t, fogFolder)
			}

			if got := keep(marked()); got.Plan != before.Plan || !reflect.DeepEqual(got.Chosen, chosen) {
				t.Errorf("nothing picked: plan %d, not %d; chapters %+v", got.Plan, before.Plan, got.Chosen)
			}
			if got := keep(marked(), FieldNarrators); !reflect.DeepEqual(got.Chosen, chosen) {
				t.Errorf("narrators picked: chapters %+v", got.Chosen)
			}
		})
	}
}
