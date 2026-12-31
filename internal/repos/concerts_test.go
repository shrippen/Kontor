package repos_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/testkit"
)

func gig(source model.OutsideService, id, date string) model.Concert {
	return model.Concert{Source: source, ID: id, Artist: "ann", Title: "Night " + id, Date: date, Time: "20:00",
		Venue: model.Venue{ID: "v", Name: "Nebelhalle", City: "Musterstadt", Country: "DE", At: &model.Point{Lat: 1.5, Lon: -2}},
		URL:   "https://example.org/" + id}
}

func ids(t *testing.T, store *repos.Concerts, fetchedSince time.Time) (out []string) {
	t.Helper()
	all, err := store.All(fetchedSince)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range all {
		out = append(out, c.ID)
	}
	return out
}

func TestConcerts(t *testing.T) {
	store := repos.NewConcerts(testkit.Database(t))
	at := time.Unix(1_000_000, 0)
	const mb, tm = model.ServiceMusicBrainz, model.ServiceTicketmaster
	first := gig(mb, "a", "2027-03-01")
	bare := gig(mb, "b", "2027-03-02")
	bare.Venue, bare.Status = model.Venue{}, model.ConcertCancelled
	if err := errors.Join(store.Replace(mb, "ann", []model.Concert{first, bare}, at),
		store.Replace(tm, "ann", []model.Concert{gig(tm, "t", "2027-02-01")}, at)); err != nil {
		t.Fatal(err)
	}
	all, err := store.All(time.Time{})
	if err != nil || len(all) != 3 || !reflect.DeepEqual(all[1], first) || !reflect.DeepEqual(all[2], bare) {
		t.Fatalf("%+v %v", all, err)
	}

	// A new answer takes the place of the old one of that source only.
	if err := store.Replace(mb, "ann", []model.Concert{gig(mb, "c", "2027-04-01")}, at); err != nil {
		t.Fatal(err)
	}
	if got := ids(t, store, time.Time{}); !reflect.DeepEqual(got, []string{"t", "c"}) {
		t.Error(got)
	}
	asked, err := store.Asked(mb)
	if err != nil || asked["ann"] != (repos.Tried{At: at, OK: true}) {
		t.Error(asked, err)
	}

	// Ticketmaster's rows fetched before a time are neither listed nor kept.
	later := at.Add(time.Hour)
	if got := ids(t, store, later); !reflect.DeepEqual(got, []string{"c"}) {
		t.Error("listed:", got)
	}
	if err := errors.Join(store.Expire(later), store.DropPast("2027-03-31")); err != nil {
		t.Fatal(err)
	}
	if got := ids(t, store, time.Time{}); !reflect.DeepEqual(got, []string{"c"}) {
		t.Error("kept:", got)
	}
	if err := store.DropPast("2027-05-01"); err != nil || ids(t, store, time.Time{}) != nil {
		t.Error("past:", err)
	}
}

func TestConcertLookups(t *testing.T) {
	store := repos.NewConcerts(testkit.Database(t))
	at := time.Unix(1_000_000, 0)
	places := []model.Venue{{ID: "v", Name: "Nebelhalle", City: "Musterstadt", At: &model.Point{Lat: 1, Lon: 2}}, {ID: "w", Name: "Keller"}}
	if err := errors.Join(store.SetPlaces(places, at), store.SetAttraction("ann", "A1", at),
		store.SetAsked(model.ServiceTicketmaster, "ann", repos.Tried{At: at})); err != nil {
		t.Fatal(err)
	}
	got, err := store.Places(at)
	if err != nil || !reflect.DeepEqual(got, map[string]model.Venue{"v": places[0], "w": places[1]}) {
		t.Error(got, err)
	}
	if got, err := store.Places(at.Add(time.Second)); err != nil || len(got) != 0 {
		t.Error("old places count:", got, err)
	}
	if id, asked, err := store.Attraction("ann"); err != nil || id != "A1" || !asked.Equal(at) {
		t.Error(id, asked, err)
	}
	if _, asked, err := store.Attraction("bo"); err != nil || !asked.IsZero() {
		t.Error(asked, err)
	}
	// Ticketmaster's ID is content of it, and goes with the rows.
	if err := store.Expire(at.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if id, _, err := store.Attraction("ann"); err != nil || id != "" {
		t.Error(id, err)
	}
}

func TestConcertSources(t *testing.T) {
	store := repos.NewConcerts(testkit.Database(t))
	at := time.Unix(1_000_000, 0)
	if err := store.SetSource(model.ServiceTicketmaster, model.TroubleBusy, at); err != nil {
		t.Fatal(err)
	}
	sources, err := store.Sources()
	if err != nil || sources[model.ServiceTicketmaster] != (repos.SourceState{Trouble: model.TroubleBusy, Ran: at}) {
		t.Error(sources, err)
	}
}
