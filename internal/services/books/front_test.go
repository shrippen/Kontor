package books

import (
	"context"
	"os"
	"slices"
	"testing"

	"kontor/internal/drivers/coverart"
	"kontor/internal/model"
	"kontor/internal/testkit"
)

// The cover of the Cover Art Archive is asked for with the release, offered
// and taken like Audible's.
func TestReleaseCover(t *testing.T) {
	w, answers, mb := brainzed(t)
	answers.front, mb.group = append(testkit.Cover(t), "archive"...), "the group"
	found := w.released(t, typed(fogBook))
	sum := pictureSum(answers.front)
	if !slices.Equal(answers.fronts, []string{releaseID + "|the group"}) || found.Offer.Cover != sum || found.CoverChoice() == nil || w.covers(t) != 1 {
		t.Fatalf("asked %q, offer %+v", answers.fronts, found.Offer)
	}
	if got := w.takeFrom(t, fieldCover).Wanted(); got.Cover != sum || got.CoverBy != model.FromMusicBrainz {
		t.Errorf("taken %q of %q", got.Cover, got.CoverBy)
	}
}

// A chosen cover of one service stays at an answer of the other, unless the
// owner chooses anew.
func TestReleaseCoverKeeps(t *testing.T) {
	for first, other := range map[model.BookService]model.BookService{model.FromAudible: model.FromMusicBrainz, model.FromMusicBrainz: model.FromAudible} {
		w, answers, _ := brainzed(t)
		answers.front = append(testkit.Cover(t), "archive"...)
		w.askOf(t, first)
		kept := w.takeFrom(t, fieldCover).Wanted().Cover

		found := w.askOf(t, other)
		if c := found.CoverChoice(); c == nil || c.Preset || found.KeptCover() != kept || w.covers(t) != 2 {
			t.Fatalf("%q after %q: %+v, keeps %q", other, first, c, found.KeptCover())
		}
		// The page as it is sent keeps it.
		picks := Picks{ID: found.Offer.Key(), Service: found.Offer.Service, Seen: found.Seen(), From: map[BookField]Source{fieldCover: sourceKept},
			Newer: func(BookField, string) bool { return false }}
		if _, err := w.Take(fogFolder, nil, picks); err != nil {
			t.Fatal(err)
		}
		if got := w.arrival(t, fogFolder).Wanted(); got.Cover != kept || got.CoverBy != first {
			t.Errorf("%q became %q of %q", kept, got.Cover, got.CoverBy)
		}

		found = w.askOf(t, other)
		if got := w.takeFrom(t, fieldCover).Wanted(); got.Cover != found.Offer.Cover || got.CoverBy != other {
			t.Errorf("chosen anew: %q of %q", got.Cover, got.CoverBy)
		}
	}
}

// Without a picture all else is there; only a failure has a reason.
func TestReleaseCoverFails(t *testing.T) {
	w, answers, _ := brainzed(t)
	for err, want := range map[error]string{nil: "", coverart.ErrBusy: "busy", coverart.ErrPicture: "picture", context.DeadlineExceeded: "away"} {
		answers.frontErr = err
		found := w.released(t, typed(fogBook))
		if o := found.Offer; o == nil || o.Title != "Fog" || o.NoCover != want || o.Cover != "" || found.Unasked != "" || found.CoverChoice() != nil {
			t.Errorf("%v: %+v", err, o)
		}
	}
}

// A cover refused once is not marked again, though another service's was
// refused since.
func TestRefusedCoverStaysSo(t *testing.T) {
	w, answers, _ := brainzed(t)
	if err := os.Remove(w.path(fogFolder + "/cover.jpg")); err != nil {
		t.Fatal(err)
	}
	w.pass(t)
	answers.front = append(testkit.Cover(t), "archive"...)
	for _, service := range []model.BookService{model.FromAudible, model.FromMusicBrainz} {
		if c := w.askOf(t, service).CoverChoice(); c == nil || !c.Preset {
			t.Fatalf("%q first: %+v", service, c)
		}
		w.takeFrom(t)
	}
	for _, service := range []model.BookService{model.FromAudible, model.FromMusicBrainz} {
		if c := w.askOf(t, service).CoverChoice(); c == nil || c.Preset {
			t.Errorf("%q again: %+v", service, c)
		}
		w.takeFrom(t)
	}
}
