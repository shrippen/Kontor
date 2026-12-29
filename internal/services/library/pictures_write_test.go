package library_test

import (
	"errors"
	"os"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
)

// offered is a world with an offered picture and a preview of writing a cover.
func offered(t *testing.T) (w world, offers *repos.Offers, owner string, planned int64) {
	t.Helper()
	w = editing(t)
	offers = repos.NewOffers(w.db)
	w.library.UsePictures(library.Pictures{Offers: offers, Looks: jobs.New()})
	owner = library.AlbumOwner(editFolder)
	if _, err := offers.Add(owner, model.Offer{Sum: "one", Picture: []byte("png"), Thumb: []byte("png")}, time.Now()); err != nil {
		t.Fatal(err)
	}
	return w, offers, owner, w.plannedCover(t)
}

// Only the preview that was shown is written.
func TestPictureWriteOfAnother(t *testing.T) {
	w, _, owner, planned := offered(t)

	for _, id := range []int64{0, planned + 1} {
		if err := w.library.AskPictureWrite(owner, editFolder, id); !errors.Is(err, library.ErrNoEdit) {
			t.Errorf("%d: %v", id, err)
		}
	}
	if _, err := os.Stat(w.path(editFolder + "/cover.png")); err == nil {
		t.Error("written")
	}
}

// A write that fails keeps the offers, so another can be picked.
func TestPictureWriteFails(t *testing.T) {
	w, offers, owner, planned := offered(t)
	// Appeared since the preview: nothing is overwritten.
	if err := os.WriteFile(w.path(editFolder+"/cover.png"), []byte("other"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := w.library.AskPictureWrite(owner, editFolder, planned); err != nil {
		t.Fatal(err)
	}
	covers := w.covers(t)
	for deadline := time.Now().Add(editWait); covers.Writing; covers = w.covers(t) {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
		time.Sleep(time.Millisecond)
	}
	if covers.Failed == nil {
		t.Error("no error")
	}
	if left, err := offers.List(owner); err != nil || len(left) != 1 {
		t.Errorf("offered: %d, %v", len(left), err)
	}
}

func (w world) covers(t *testing.T) library.Covers {
	t.Helper()
	covers, err := w.library.Covers(editFolder)
	if err != nil {
		t.Fatal(err)
	}
	return covers
}
