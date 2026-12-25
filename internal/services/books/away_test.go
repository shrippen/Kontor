package books

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/testkit"
)

// hides are what can be gone for a while: a book, or all, as a mount point without its disk.
var hides = map[string]string{"the book": fogFolder, "its library": "auto/Audiobooks", "the inbox": "auto"}

// hide takes a folder of the inbox away until it is shown again.
func (w intake) hide(t *testing.T, folder string) (show func()) {
	t.Helper()
	dir, aside := w.path(folder), filepath.Join(t.TempDir(), "aside")
	must(t, os.Rename(dir, aside))
	mount := !strings.HasPrefix(folder, hides["its library"]+"/")
	if mount {
		must(t, os.Mkdir(dir, 0o755))
	}
	return func() {
		t.Helper()
		if mount {
			must(t, os.Remove(dir))
		}
		must(t, os.MkdirAll(filepath.Dir(dir), 0o755)) // Kontor removes it with the last book
		must(t, os.Rename(aside, dir))
	}
}

// known counts the books Kontor knows of, also those that are away.
func (w intake) known(t *testing.T) (n int) {
	t.Helper()
	must(t, w.db.QueryRow("SELECT count(*) FROM waiting_books").Scan(&n))
	return n
}

// unlisted has some looks go by, during which nothing tells of a book.
func (w intake) unlisted(t *testing.T) {
	t.Helper()
	for range 3 {
		w.watched(t)
		_, err := w.Arrival(fogFolder)
		all, listed := w.Arrivals()
		count, counted := w.Waiting()
		if !errors.Is(err, ErrNoBook) || len(all) != 0 || count != (model.Count{}) || errors.Join(listed, counted) != nil {
			t.Errorf("listed while it is away: %v, %d, %+v, %v %v", err, len(all), count, listed, counted)
		}
	}
}

// A book that is gone for a while is still the owner's, with all he entered.
func TestAwayKeepsOwner(t *testing.T) {
	begins := map[string]Edits{"a title and a preview": {FieldTitle: "Mist"}, "a preview": nil}
	for what, folder := range hides {
		for begin, edits := range begins {
			t.Run(what+", "+begin, func(t *testing.T) {
				t.Parallel()
				w, _ := newAuto(t)
				testkit.Audio(t, w.path(fogFolder+"/1.mp3"), sureTags())
				w.pass(t)
				must(t, w.AskPreview(fogFolder, edits))
				w.idle(t)
				before := w.arrival(t, fogFolder)

				show := w.hide(t, folder)
				w.unlisted(t)
				show()
				w.watched(t)
				if got := w.onShelf(t); got != "" {
					t.Fatalf("taken in unasked: %s", got)
				}
				found := w.arrival(t, fogFolder)
				if found.Wanted().Title != before.Wanted().Title || found.Change == nil || found.Change.ID != before.Change.ID {
					t.Fatalf("back with %q, preview %v", found.Wanted().Title, found.Change)
				}
				w.stored(t, found) // what was joined is there too
			})
		}
	}
}

// With other files only that it is his is left: what he entered was for another book.
func TestAwayOtherFiles(t *testing.T) {
	for name, forget := range map[string]string{
		"noted":                        "",
		"begun before Kontor noted it": "UPDATE waiting_books SET auto = ''",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, answers := newAuto(t)
			answers.cover = testkit.Cover(t)
			testkit.Audio(t, w.path(fogFolder+"/1.mp3"), sureTags())
			w.pass(t)
			w.asked(t, fogBook, cleanFog.ASIN)
			must(t, w.AskPreview(fogFolder, Edits{FieldTitle: "Mist"}))
			w.idle(t)
			if _, err := w.db.Exec(forget); err != nil {
				t.Fatal(err)
			}

			show := w.hide(t, fogFolder)
			w.unlisted(t)
			show()
			testkit.Audio(t, w.path(fogFolder+"/2.mp3"), sureTags())
			w.watched(t)
			if got := w.onShelf(t); got != "" {
				t.Fatalf("taken in unasked: %s", got)
			}
			found := w.arrival(t, fogFolder)
			if found.Held() != model.HeldOwner || found.Draft != nil || found.Offer != nil || found.Search != nil || found.Plan != 0 || found.Work != "" || w.covers(t) != 0 {
				t.Errorf("held %q, draft %v, offer %v, plan %d in %q, %d covers", found.Held(), found.Draft, found.Offer, found.Plan, found.Work, w.covers(t))
			}
		})
	}
}

// Nor is it forgotten how often it failed, and what Audible said of it.
func TestAwayKeepsTries(t *testing.T) {
	w, answers := newAuto(t)
	answers.same = true
	clock := newClock()
	w.in.now = clock.now
	w.joiner.do = func(context.Context, string) error { return errDamaged }
	testkit.Audio(t, w.path(fogFolder+"/1.mp3"), sureTags())
	w.watched(t)
	if len(w.joiner.calls) != 1 || len(answers.asked) != 1 {
		t.Fatalf("joined %d times, asked %q", len(w.joiner.calls), answers.asked)
	}

	show := w.hide(t, fogFolder)
	w.unlisted(t)
	show()
	w.watched(t)
	if held := w.arrival(t, fogFolder).Held(); held != model.HeldFailed || len(w.joiner.calls) != 1 || len(answers.asked) != 1 {
		t.Errorf("held %q, joined %d times, asked %q", held, len(w.joiner.calls), answers.asked)
	}
	if n := len(w.tree(t, novels, model.RootWork)); n != 0 {
		t.Errorf("%d files lie in work", n)
	}
}

// Away for long, what he entered is forgotten, but not that it is his.
func TestAwayEnds(t *testing.T) {
	w, _ := newAuto(t)
	testkit.Audio(t, w.path(fogFolder+"/1.mp3"), sureTags())
	w.pass(t)
	must(t, w.AskPreview(fogFolder, Edits{FieldTitle: "Mist"}))
	w.idle(t)
	show := w.hide(t, fogFolder)
	gone := time.Now()
	for _, c := range []struct {
		after time.Duration
		rows  int
	}{{0, 1}, {awayKept - time.Hour, 1}, {awayKept + time.Hour, 0}} {
		must(t, w.Pass(context.Background(), gone.Add(c.after)))
		w.idle(t)
		if n, joined := w.known(t), len(w.tree(t, novels, model.RootWork)); n != c.rows || joined != c.rows {
			t.Errorf("after %v: %d kept, %d joined", c.after, n, joined)
		}
	}
	show()
	w.watched(t)
	if found := w.arrival(t, fogFolder); w.onShelf(t) != "" || found.Draft != nil || found.Held() != model.HeldOwner {
		t.Errorf("in the library: %q, draft %v, held %q", w.onShelf(t), found.Draft, found.Held())
	}
}

// A book that Kontor took in is not away, also if nothing took it off the list.
func TestAwayNotTaken(t *testing.T) {
	w, _ := newAuto(t)
	testkit.Audio(t, w.path(fogFolder+"/1.mp3"), sureTags())
	w.pass(t)
	must(t, w.AskPreview(fogFolder, nil))
	w.idle(t)
	must(t, w.changes[novels].Apply(w.arrival(t, fogFolder).Change.ID)) // as the command line does
	w.pass(t)
	if n := w.known(t); n != 0 {
		t.Errorf("%d kept", n)
	}
}

// Gone while Kontor joins it by itself, it leaves nothing in the work folder, and is taken
// in once it is back.
func TestAwayWhileJoined(t *testing.T) {
	w, _ := newAuto(t)
	testkit.Audio(t, w.path(fogFolder+"/1.mp3"), sureTags())
	var show func()
	w.joiner.do = func(ctx context.Context, to string) error {
		w.joiner.do = nil
		show = w.hide(t, fogFolder)
		testkit.Audio(t, to, nil)
		return w.Pass(ctx, time.Now())
	}
	w.watched(t)
	w.unlisted(t)
	if n := w.joinedNow(t); n != 0 || w.known(t) != 1 {
		t.Errorf("%d joined files lie in work", n)
	}
	show()
	w.waited(t)
	w.watched(t)
	if got := w.onShelf(t); got != "Ann Lee/Fog/Fog.m4b" {
		t.Errorf("in the library: %q", got)
	}
}

// Files that are not the very same are another book, and the old folder keeps its own.
func TestAwayNotRenamed(t *testing.T) {
	w, _ := newAuto(t)
	testkit.Audio(t, w.path(fogFolder+"/1.mp3"), sureTags())
	w.pass(t)
	must(t, w.Save(fogFolder, Edits{FieldTitle: "Mist"}))
	show := w.hide(t, fogFolder)
	const other = "auto/Audiobooks/Rain"
	testkit.Audio(t, w.path(other+"/1.mp3"), with("ALBUM", "Rain", "ASIN", "B000000008"))
	w.pass(t)
	if found := w.arrival(t, other); found.Draft != nil || noted(found.WaitingBook).Owner {
		t.Errorf("draft %v", found.Draft)
	}
	show()
	w.pass(t)
	if found := w.arrival(t, fogFolder); found.Draft == nil || found.Draft.Title != "Mist" {
		t.Errorf("draft %v", found.Draft)
	}
}
