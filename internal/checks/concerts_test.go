package checks

import (
	"reflect"
	"testing"

	"kontor/internal/model"
)

// home is the middle of the circle: one degree of latitude is 111 km.
var home = Circle{Home: model.Point{Lat: 10, Lon: 10}, RadiusKm: 100}

type gigAt struct {
	source model.OutsideService
	id     string
	artist string
	date   string
	time   string
	venue  string
	lat    float64 // 0: not placed
	status model.ConcertStatus
}

const (
	mbz = model.ServiceMusicBrainz
	tkm = model.ServiceTicketmaster
)

func concert(s gigAt) model.Concert {
	c := model.Concert{Source: s.source, ID: s.id, Artist: s.artist, Date: s.date, Time: s.time, Status: s.status,
		Venue: model.Venue{Name: s.venue}, URL: "https://example.org/" + s.id}
	if s.lat != 0 {
		c.Venue.At = &model.Point{Lat: s.lat, Lon: 10}
	}
	return c
}

// brief is what of the outcome the tests look at.
func brief(near []Near) (out []string) {
	for _, n := range near {
		line := n.Date + " " + n.Time + " " + n.Artist + " " + n.ID + string(n.Status)
		for _, l := range n.Links {
			line += " " + string(l.Source)
		}
		out = append(out, line)
	}
	return out
}

func TestConcertsMerged(t *testing.T) {
	for name, c := range map[string]struct {
		found []gigAt
		want  []string
	}{
		"same venue name": {
			[]gigAt{{mbz, "m", "ann", "2027-03-01", "", "Nebel Halle", 0, ""}, {tkm, "t", "ann", "2027-03-01", "20:00", "nebel-halle", 10.1, ""}},
			[]string{"2027-03-01 20:00 ann t ticketmaster musicbrainz"}},
		"within a kilometre": {
			[]gigAt{{mbz, "m", "ann", "2027-03-01", "20:00", "Hall", 10.1, model.ConcertCancelled}, {tkm, "t", "ann", "2027-03-01", "", "Other", 10.105, ""}},
			[]string{"2027-03-01 20:00 ann mcancelled musicbrainz ticketmaster"}},
		"farther apart": {
			[]gigAt{{mbz, "m", "ann", "2027-03-01", "", "Hall", 10.1, ""}, {tkm, "t", "ann", "2027-03-01", "", "Other", 10.12, ""}},
			[]string{"2027-03-01  ann m musicbrainz", "2027-03-01  ann t ticketmaster"}},
		"another day, another artist": {
			[]gigAt{{mbz, "m", "ann", "2027-03-01", "", "Hall", 10.1, ""}, {tkm, "t", "ann", "2027-03-02", "", "Hall", 10.1, ""},
				{tkm, "u", "bo", "2027-03-01", "", "Hall", 10.1, ""}},
			[]string{"2027-03-01  ann m musicbrainz", "2027-03-01  bo u ticketmaster", "2027-03-02  ann t ticketmaster"}},
		"nameless venues are not the same": {
			[]gigAt{{mbz, "m", "ann", "2027-03-01", "", "", 10.1, ""}, {tkm, "t", "ann", "2027-03-01", "", "", 10.3, ""}},
			[]string{"2027-03-01  ann m musicbrainz", "2027-03-01  ann t ticketmaster"}},
		"one link for each source": {
			[]gigAt{{tkm, "t", "ann", "2027-03-01", "20:00", "Hall", 10.1, ""}, {tkm, "u", "ann", "2027-03-01", "20:00", "Hall", 10.1, ""}},
			[]string{"2027-03-01 20:00 ann t ticketmaster"}},
	} {
		var found []model.Concert
		for _, s := range c.found {
			found = append(found, concert(s))
		}
		near, _ := Concerts(found, home, "2027-01-01")
		if got := brief(near); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

func TestConcertsNear(t *testing.T) {
	found := []model.Concert{
		concert(gigAt{mbz, "late", "ann", "2027-05-01", "", "Hall", 10.8, ""}), // 89 km
		concert(gigAt{mbz, "far", "ann", "2027-04-01", "", "Far", 11.0, ""}),   // 111 km
		concert(gigAt{mbz, "lost", "ann", "2027-04-02", "", "Nowhere", 0, ""}), // no coordinates
		concert(gigAt{mbz, "past", "ann", "2026-12-31", "", "Hall", 10.1, ""}),
		concert(gigAt{mbz, "today", "ann", "2027-01-01", "", "Hall", 10.1, ""}),
	}
	found[4].URL = "javascript:alert(1)"
	near, unplaced := Concerts(found, home, "2027-01-01")
	want := []string{"2027-01-01  ann today", "2027-05-01  ann late musicbrainz"}
	if got := brief(near); !reflect.DeepEqual(got, want) || unplaced != 1 {
		t.Errorf("%q %d", got, unplaced)
	}
	if d := near[1].Distance; d < 88 || d > 90 {
		t.Error("distance:", d)
	}
}
