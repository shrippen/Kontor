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
	if page, err := w.Overview(); err != nil || len(page.Fresh) != 1 || !page.Fresh[0].Fetched {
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
	if want := []string{"Ann – Title 2 – hires", "Ann – Title 2 – hires"}; !reflect.DeepEqual(w.getter.queued, want) {
		t.Errorf("queued %q", w.getter.queued)
	}
}
