package web_test

import (
	"context"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"kontor/internal/drivers/ffmpeg"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/books"
	"kontor/internal/testkit"
)

const heap = "auto/Audiobooks/Weather"

// quickJoiner makes an m4b of nothing at once.
type quickJoiner struct{ t *testing.T }

func (j quickJoiner) Join(_ context.Context, _ []ffmpeg.Part, _ []model.Chapter, to string, _ func(time.Duration)) error {
	testkit.Audio(j.t, to, nil)
	return nil
}

// add lays a file into the heap and has it listed.
func (a arrivals) add(t *testing.T, name, album, author string) {
	t.Helper()
	testkit.Audio(t, filepath.Join(a.inbox, heap, name), model.Tags{"ALBUM": {album}, "ARTIST": {author}})
	if err := a.books.Pass(context.Background(), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
}

// preview has one made of the heap and returns the button that stores it.
func (a arrivals) preview(t *testing.T) url.Values {
	t.Helper()
	if err := a.books.AskPreview(heap, nil); err != nil {
		t.Fatal(err)
	}
	found := a.idle(heap)
	if found.Change == nil {
		t.Fatal(found.Failed)
	}
	return url.Values{"folder": {heap}, "change": {strconv.FormatInt(found.Change.ID, 10)}}
}

// Files of two books are told on the page. Taking them in as one asks first,
// and the yes of an older page counts for nothing.
func TestArrivalMixed(t *testing.T) {
	const store = "/eingang/hoerbuch/einlagern"
	a := newArrivals(t)
	a.books.UseInbox(books.Inbox{Waiting: repos.NewWaitingBooks(a.db), Queue: a.queue, Joiner: quickJoiner{t}})
	a.serve(t)
	a.add(t, "fog.mp3", "<Fog>", "Ann")
	a.add(t, "sea.mp3", "Sea", "Bob")
	button := a.preview(t)
	a.page(t, arrivalAt("", heap), "verschiedene Alben oder Autoren", "das Kapitel als Album", "der Sprecher im Künstlerfeld", "&lt;Fog&gt;", "Bob", "sea.mp3")
	a.page(t, "/eingang", "mehrere Bücher?")

	status, body := postBody(t, a.server, store, button)
	if status != http.StatusOK || !strings.Contains(body, "Als ein einziges Buch einlagern?") || !strings.Contains(body, "sea.mp3") {
		t.Fatalf("not asked: %d\n%s", status, body)
	}
	yes := url.Values{}
	for _, m := range formInput.FindAllStringSubmatch(body, -1) {
		yes.Set(m[1], m[2])
	}
	bare := url.Values{"folder": button["folder"], "change": button["change"], "confirm": {"1"}}
	if status, _ := postBody(t, a.server, store, bare); status != http.StatusConflict {
		t.Errorf("a yes to nothing: %d", status)
	}

	a.add(t, "sun.mp3", "Sun", "Cid")
	yes["change"] = a.preview(t)["change"]
	if status, body := postBody(t, a.server, store, yes); status != http.StatusConflict || !strings.Contains(body, "inzwischen etwas anderes") || !strings.Contains(body, "sun.mp3") {
		t.Errorf("the yes of an older page: %d", status)
	}
	if found := a.idle(heap); found.Folder != heap {
		t.Fatal("taken in")
	}

	yes.Set("seen", a.idle(heap).Mix.Seen())
	if status, to := postLocation(t, a.server, store, yes); status != http.StatusSeeOther || to != "/eingang" {
		t.Errorf("a yes: %d %s", status, to)
	}
	if a.idle(heap); strings.Contains(a.page(t, "/eingang"), "Weather") {
		t.Error("still in the inbox")
	}
}

// Where each file has its chapter as the album, the table does not push all
// else off the page.
func TestArrivalMixedMany(t *testing.T) {
	a := newArrivals(t)
	for i := range 8 {
		a.add(t, strconv.Itoa(i+1)+".mp3", "Chapter "+strconv.Itoa(i+1), "Ann")
	}
	body := a.page(t, arrivalAt("", heap), "Weitere verschiedene Angaben: 3")
	if before, _, _ := strings.Cut(body, "Weitere verschiedene"); !strings.Contains(before, "Chapter 5</td>") || strings.Contains(before, "Chapter 6</td>") {
		t.Error("not the first five at once")
	}
}
