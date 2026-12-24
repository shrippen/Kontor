package watch

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"kontor/internal/model"
)

// watchToFetch watches Ann with one new and one old album.
func watchToFetch(t *testing.T, w *world, mode model.WatchMode) {
	t.Helper()
	w.source.groups[ann] = []model.ReleaseGroup{album("1", today()), album("2", "1990"), album("3", "2999")}
	if err := w.Watch(model.WatchArtist, []model.Artist{{ID: ann, Name: "Ann"}}); err != nil {
		t.Fatal(err)
	}
	if err := w.SetProfile(model.Watched{ID: ann, Since: today(), Kinds: []string{model.KindAlbum}, Mode: mode, Quality: model.QualityHiRes}); err != nil {
		t.Fatal(err)
	}
}

// A new release is fetched once, in the wanted quality, also after a
// restart; without a source, or when the downloads refuse, a later pass does
// it. The old and the announced one stay.
func TestFetchNew(t *testing.T) {
	w := newWorld(t)
	watchToFetch(t, w, model.WatchFetch)
	now := time.Now()

	w.pass(t, now)
	w.getter.ready, w.getter.down = true, true
	if err := w.Pass(context.Background(), now); err == nil || len(w.outbox.sent) != 1 {
		t.Errorf("%v, sent %q", err, w.outbox.sent)
	}
	if len(w.getter.queued) != 0 {
		t.Fatalf("queued %q", w.getter.queued)
	}

	w.getter.down = false
	w.pass(t, now)
	w.open(t)
	w.pass(t, now.Add(maxAge))
	if want := []string{"Ann – Title 1 – hires"}; !reflect.DeepEqual(w.getter.queued, want) {
		t.Errorf("queued %q", w.getter.queued)
	}
	if page, err := w.Overview(); err != nil || len(page.Fresh) != 1 || page.Fresh[0].Got != model.DownloadWaiting {
		t.Errorf("%+v, %v", page.Fresh, err)
	}
}

// Who only wants to be told gets nothing by itself; asked, any release of
// the artist is fetched, also an old one, and again.
func TestFetchAsked(t *testing.T) {
	w := newWorld(t)
	watchToFetch(t, w, model.WatchTell)
	w.getter.ready = true
	w.pass(t, time.Now())
	if len(w.getter.queued) != 0 {
		t.Fatalf("queued %q", w.getter.queued)
	}

	for range 2 {
		if err := w.Fetch(ann, album("2", "").ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Fetch(ann, album("9", "").ID); !errors.Is(err, ErrNoRelease) {
		t.Errorf("%v", err)
	}
	if want := []string{"Ann – Title 2 – hires"}; !reflect.DeepEqual(w.getter.queued, want) {
		t.Errorf("queued %q", w.getter.queued)
	}
}

// A release of this year, whose day is not known, is told but not fetched:
// it may come later, or have come before the artist was watched.
func TestFetchWaitsForDay(t *testing.T) {
	w := newWorld(t)
	watchToFetch(t, w, model.WatchFetch)
	w.source.groups[ann] = []model.ReleaseGroup{album("4", today()[:len("2006")])}
	w.getter.ready = true
	w.pass(t, time.Now())
	if len(w.getter.queued) != 0 || len(w.outbox.sent) != 1 {
		t.Errorf("queued %q, sent %q", w.getter.queued, w.outbox.sent)
	}
}

// What failed is tried again a day later, for a month; what the owner
// deleted only when asked.
func TestFetchFailed(t *testing.T) {
	w := newWorld(t)
	watchToFetch(t, w, model.WatchFetch)
	w.getter.ready = true
	now := time.Now()
	w.pass(t, now)

	w.getter.end(t, 1, model.DownloadFailed, now)
	if page, err := w.Overview(); err != nil || page.Fresh[0].Got != model.DownloadFailed {
		t.Errorf("%+v, %v", page.Fresh, err)
	}
	w.pass(t, now.Add(time.Hour))
	w.pass(t, now.Add(25*time.Hour))
	w.getter.end(t, 1, model.DownloadFailed, now.Add(26*time.Hour))
	w.pass(t, now.Add(40*24*time.Hour))
	if err := w.Fetch(ann, album("1", "").ID); err != nil {
		t.Fatal(err)
	}

	if err := w.getter.store.Delete(1); err != nil {
		t.Fatal(err)
	}
	w.pass(t, now.Add(50*time.Hour))
	if page, err := w.Overview(); err != nil || page.Fresh[0].Got != "" {
		t.Errorf("%+v, %v", page.Fresh, err)
	}
	if err := w.Fetch(ann, album("1", "").ID); err != nil {
		t.Fatal(err)
	}
	if want := []string{"Ann – Title 1 – hires", "again 1", "again 1", "Ann – Title 1 – hires"}; !reflect.DeepEqual(w.getter.queued, want) {
		t.Errorf("queued %q", w.getter.queued)
	}
}

// An artist nothing here names is asked for by the name MusicBrainz has.
func TestFetchUnknownArtist(t *testing.T) {
	w := newWorld(t)
	w.source.groups[bo] = []model.ReleaseGroup{album("1", "1990")}
	w.getter.ready = true
	if err := w.releases(context.Background(), bo, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := w.Fetch(bo, album("1", "").ID); err != nil {
		t.Fatal(err)
	}
	if want := []string{"Bo – Title 1 – lossless"}; !reflect.DeepEqual(w.getter.queued, want) {
		t.Errorf("queued %q", w.getter.queued)
	}
}

// Watched from its page before anything was loaded, an artist has only its
// ID for a name: it is fetched by the name learned with its releases.
func TestFetchWatchedUnnamed(t *testing.T) {
	w := newWorld(t)
	w.source.groups[bo] = []model.ReleaseGroup{album("1", today())}
	w.getter.ready = true
	if err := w.Watch(model.WatchArtist, []model.Artist{{ID: bo, Name: bo}}); err != nil {
		t.Fatal(err)
	}
	if err := w.SetProfile(model.Watched{ID: bo, Since: today(), Kinds: []string{model.KindAlbum}, Mode: model.WatchFetch, Quality: model.QualityLossless}); err != nil {
		t.Fatal(err)
	}
	w.pass(t, time.Now())
	if want := []string{"Bo – Title 1 – lossless"}; !reflect.DeepEqual(w.getter.queued, want) {
		t.Errorf("queued %q", w.getter.queued)
	}
	if page, err := w.Discography(bo); err != nil || page.Name != "Bo" || !page.CanFetch {
		t.Errorf("%q %v %v", page.Name, page.CanFetch, err)
	}
}

// What the library has already is not tried again each day, but in another
// quality once the owner wants that.
func TestFetchHave(t *testing.T) {
	w := newWorld(t)
	watchToFetch(t, w, model.WatchFetch)
	w.getter.ready = true
	now := time.Now()
	w.pass(t, now)
	w.getter.end(t, 1, model.DownloadFailed, now, model.Flaw{Kind: model.FlawHave})
	w.pass(t, now.Add(25*time.Hour))
	if len(w.getter.queued) != 1 {
		t.Errorf("queued %q", w.getter.queued)
	}

	if err := w.SetProfile(model.Watched{ID: ann, Since: today(), Kinds: []string{model.KindAlbum}, Mode: model.WatchTell, Quality: model.QualityLossless}); err != nil {
		t.Fatal(err)
	}
	if err := w.Fetch(ann, album("1", "").ID); err != nil {
		t.Fatal(err)
	}
	if want := []string{"Ann – Title 1 – hires", "Ann – Title 1 – lossless"}; !reflect.DeepEqual(w.getter.queued, want) {
		t.Errorf("queued %q", w.getter.queued)
	}
}

// A page opened before the name was learned sends the ID again: the learned
// name counts.
func TestWatchLearnedName(t *testing.T) {
	w := newWorld(t)
	w.source.groups[bo] = []model.ReleaseGroup{album("1", "1990")}
	if err := w.releases(context.Background(), bo, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := w.Watch(model.WatchArtist, []model.Artist{{ID: bo, Name: bo}}); err != nil {
		t.Fatal(err)
	}
	if page, err := w.Discography(bo); err != nil || page.Name != "Bo" {
		t.Errorf("%q %v", page.Name, err)
	}
}

// What seems to lack may lie in a folder nobody may look into: nothing is fetched by
// itself until it can be read.
func TestFetchShut(t *testing.T) {
	w := newWorld(t)
	watchToFetch(t, w, model.WatchFetch)
	w.getter.ready = true
	now := time.Now()
	if err := w.albums.SetShut(model.Shut{"Ann"}); err != nil {
		t.Fatal(err)
	}
	if w.pass(t, now); len(w.getter.queued) != 0 {
		t.Errorf("queued %q", w.getter.queued)
	}
	// What a check of the disk left at the top has no albums.
	if err := w.albums.SetShut(model.Shut{"lost+found"}); err != nil {
		t.Fatal(err)
	}
	if w.pass(t, now); len(w.getter.queued) != 1 {
		t.Errorf("queued %q", w.getter.queued)
	}
}
