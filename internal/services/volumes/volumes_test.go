package volumes

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
	"kontor/internal/testkit"
)

// shop is Audible with made-up books; it notes what it was asked.
type shop struct {
	books   []model.ShopBook
	volumes []model.ShopVolume
	err     error
	asked   []string
	of      func(asins []string) ([]model.ShopBook, error) // instead of books and err
}

func (s *shop) Books(_ context.Context, asins []string, _ string) ([]model.ShopBook, error) {
	s.asked = append(s.asked, asins...)
	if s.of != nil {
		return s.of(asins)
	}
	return s.books, s.err
}

func (s *shop) Volumes(_ context.Context, series, _ string) ([]model.ShopVolume, error) {
	s.asked = append(s.asked, series)
	return s.volumes, s.err
}

var today = time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)

type world struct {
	*Service
	db    *sql.DB
	shop  *shop
	queue *jobs.Queue
}

func put(t *testing.T, d *sql.DB, folder, series, part, asin string) {
	t.Helper()
	book := model.BookEntry{Folder: folder}
	book.Title, book.ASIN = folder, asin
	if series != "" {
		book.Series = []model.BookSeries{{Name: series, Part: part}}
	}
	if err := repos.NewBooks(d, "books").Put(book); err != nil {
		t.Fatal(err)
	}
}

func newWorld(t *testing.T) *world {
	d := testkit.Database(t)
	w := &world{db: d, shop: &shop{
		books:   []model.ShopBook{{ASIN: "A000000001", Language: "german", Series: []model.ShopSeries{{ASIN: "S1", Name: "Weather", Part: "1"}}}},
		volumes: []model.ShopVolume{{ASIN: "A000000001", Part: "1", Date: "2020-01-01"}, {ASIN: "A000000002", Part: "2", Date: "2020-01-01"}},
	}, queue: jobs.New()}
	w.Service = New(Parts{Store: repos.NewVolumes(d), Libraries: map[string]Library{"books": {Books: repos.NewBooks(d, "books"), Shop: "de"}},
		Waiting: repos.NewWaitingBooks(d), Catalogue: w.shop, Queue: w.queue})
	put(t, d, "Fog", "Weather", "1", "A000000001")
	put(t, d, "Lone", "Other", "1", "")
	return w
}

// serve runs what was asked, then stops.
func (w *world) serve(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); w.queue.Serve(ctx) }()
	for deadline := time.Now().Add(10 * time.Second); len(w.queue.List()) > 0; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the queue stands")
		}
	}
	cancel()
	<-done
}

func (w *world) of(t *testing.T, name string) State {
	t.Helper()
	found, err := w.Of("books", []string{name}, today)
	if err != nil {
		t.Fatal(err)
	}
	return found[name]
}

func TestAsk(t *testing.T) {
	w := newWorld(t)
	if got := w.of(t, "Weather"); got.Known || got.NoASIN || got.Waiting {
		t.Errorf("before: %+v", got)
	}
	if got := w.of(t, "Other"); !got.NoASIN {
		t.Errorf("without ASIN: %+v", got)
	}
	if len(w.shop.asked) > 0 {
		t.Error("the page asked:", w.shop.asked)
	}

	if err := w.Ask("books", "weather "); err != nil {
		t.Fatal(err)
	}
	if got := w.of(t, "Weather"); !got.Waiting {
		t.Errorf("queued: %+v", got)
	}
	w.serve(t)
	got := w.of(t, "Weather")
	if !got.Known || got.Rows[0].Have != 1 || got.Rows[0].All != 2 || len(got.Rows[0].Missing) != 1 || got.Waiting {
		t.Errorf("after: %+v", got)
	}
	if !slices.Equal(w.shop.asked, []string{"A000000001", "S1"}) {
		t.Error(w.shop.asked)
	}
	if err := w.Ask("none", "Weather"); !errors.Is(err, ErrNoLibrary) {
		t.Error(err)
	}
}

// The API tells the key of a job, so it has to be readable.
func TestAskKey(t *testing.T) {
	w := newWorld(t)
	if err := w.Ask("books", "Weather"); err != nil {
		t.Fatal(err)
	}
	if got := w.queue.List(); len(got) != 1 || got[0].Key != "books/weather" {
		t.Errorf("queued %+v", got)
	}
}

// A book waiting in the inbox of the library is there.
func TestWaitingCounts(t *testing.T) {
	w := newWorld(t)
	if err := w.AskAll("books"); err != nil {
		t.Fatal(err)
	}
	w.serve(t)
	if _, err := w.db.Exec(`INSERT INTO waiting_books (folder, library, entry, problem) VALUES ('auto/books/Rain', 'books', ?, '')`,
		`{"Folder":"auto/books/Rain","Title":"Rain","Series":[{"Name":"Weather","Part":"2"}]}`); err != nil {
		t.Fatal(err)
	}
	if got := w.of(t, "Weather"); got.Rows[0].Have != 2 || len(got.Rows[0].Missing) != 0 {
		t.Errorf("%+v", got)
	}
}

// A book waiting without a series in its tags counts by its ASIN.
func TestWaitingByASIN(t *testing.T) {
	w := newWorld(t)
	if err := w.AskAll("books"); err != nil {
		t.Fatal(err)
	}
	w.serve(t)
	if _, err := w.db.Exec(`INSERT INTO waiting_books (folder, library, entry, problem) VALUES ('auto/books/Rain', 'books', ?, '')`,
		`{"Folder":"auto/books/Rain","Title":"Rain","ASIN":"A000000002"}`); err != nil {
		t.Fatal(err)
	}
	if got := w.of(t, "Weather"); got.Rows[0].Have != 2 || len(got.Rows[0].Missing) != 0 {
		t.Errorf("%+v", got)
	}
}

// Every book of a long series is asked about, not only as many as one request
// takes.
func TestAskAllBooks(t *testing.T) {
	w := newWorld(t)
	for i := range 60 {
		asin := fmt.Sprintf("B%09d", i)
		put(t, w.db, asin, "Long", strconv.Itoa(i+1), asin)
	}
	asked := 0
	w.shop.of = func(asins []string) ([]model.ShopBook, error) {
		asked += len(asins)
		return nil, nil
	}
	if err := w.Ask("books", "Long"); err != nil {
		t.Fatal(err)
	}
	w.serve(t)
	if asked != 60 {
		t.Errorf("asked about %d books", asked)
	}
}

// A failure keeps the old answer and says why.
func TestAskFails(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	if err := w.askEach(ctx, "books", []string{"weather"}, today); err != nil {
		t.Fatal(err)
	}
	w.shop.err = errors.New("audible series: too many requests")
	if err := w.askEach(ctx, "books", []string{"weather"}, today); err != nil {
		t.Fatal(err)
	}
	if got := w.of(t, "Weather"); got.Failed != w.shop.err.Error() || !got.Known || got.Rows[0].All != 2 {
		t.Errorf("%+v", got)
	}
}

func TestRenew(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	if err := w.Renew(ctx, today); err != nil || len(w.shop.asked) > 0 {
		t.Fatal("asked for the first time:", w.shop.asked, err)
	}
	if err := w.askEach(ctx, "books", []string{"weather"}, today); err != nil {
		t.Fatal(err)
	}
	gone := repos.AskedSeries{Library: "books", Series: "left", At: today}
	if err := w.parts.Store.Put(gone); err != nil {
		t.Fatal(err)
	}

	w.shop.asked = nil
	if err := w.Renew(ctx, today.Add(renewAfter-time.Hour)); err != nil || len(w.shop.asked) > 0 {
		t.Fatal("within the week:", w.shop.asked, err)
	}
	if err := w.Renew(ctx, today.Add(renewAfter)); err != nil || len(w.shop.asked) != 2 {
		t.Fatal("after a week:", w.shop.asked, err)
	}
	if asked, err := w.parts.Store.All(); err != nil || len(asked) != 1 {
		t.Error("the series that left stays:", asked, err)
	}
}

// A series Audible does not know is an answer: it ends no run, however many
// there are in a row.
func TestUnknownSeriesEndNothing(t *testing.T) {
	w := newWorld(t)
	for _, name := range []string{"A1", "A2", "A3"} {
		put(t, w.db, name, name, "1", "X00000000"+name[1:])
	}
	weather := w.shop.books
	w.shop.of = func(asins []string) ([]model.ShopBook, error) {
		if asins[0] == "A000000001" {
			return weather, nil
		}
		return nil, nil
	}
	if err := w.AskAll("books"); err != nil {
		t.Fatal(err)
	}
	w.serve(t)
	if got := w.of(t, "Weather"); got.Asked.IsZero() {
		t.Errorf("never asked: %+v", got)
	}
}

// After a run an outage ended, the next begins with what was never asked.
func TestNeverAskedFirst(t *testing.T) {
	w := newWorld(t)
	for _, name := range []string{"A1", "A2", "A3"} {
		put(t, w.db, name, name, "1", "X00000000"+name[1:])
	}
	w.shop.err = errors.New("audible series: status 503")
	for range 2 {
		if err := w.AskAll("books"); err != nil {
			t.Fatal(err)
		}
		w.serve(t)
	}
	if got := w.of(t, "Weather"); got.Asked.IsZero() {
		t.Errorf("never asked: %+v", got)
	}
}

// Of the series a book is in, ours is the one with our name, else with our
// numbers; books elsewhere add theirs.
func TestChoose(t *testing.T) {
	ours := []model.BookEntry{{Folder: "a"}}
	ours[0].ASIN = "A"
	ours[0].Series = []model.BookSeries{{Name: "City Watch", Part: "1"}}
	in := func(asin string, series ...model.ShopSeries) model.ShopBook {
		return model.ShopBook{ASIN: asin, Series: series}
	}
	disc, watch := model.ShopSeries{ASIN: "1", Name: "Disc", Part: "8"}, model.ShopSeries{ASIN: "2", Name: "City-Watch", Part: "3"}
	other := model.ShopSeries{ASIN: "3", Name: "Watch", Part: "1"}

	for _, c := range []struct {
		there []model.ShopBook
		want  []string
	}{
		{[]model.ShopBook{in("A", disc, watch)}, []string{"2"}},
		{[]model.ShopBook{in("A", disc, other)}, []string{"3"}},
		{[]model.ShopBook{in("A", disc, watch), in("B", disc)}, []string{"2", "1"}},
		{[]model.ShopBook{in("A")}, nil},
	} {
		var got []string
		for _, series := range choose(ours, c.there) {
			got = append(got, series.ASIN)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%+v: %v, want %v", c.there, got, c.want)
		}
	}
}
