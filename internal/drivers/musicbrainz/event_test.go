package musicbrainz

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"golang.org/x/time/rate"

	"kontor/internal/model"
)

const (
	annMBID  = "11111111-1111-1111-1111-111111111111"
	boMBID   = "22222222-2222-2222-2222-222222222222"
	hallMBID = "33333333-3333-3333-3333-333333333333"
)

// asking returns a client of a server that answers with answer, and the
// addresses asked.
func asking(t *testing.T, answer func(r *http.Request) string) (*Client, *[]*http.Request) {
	t.Helper()
	var asked []*http.Request
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r)
		w.Write([]byte(answer(r)))
	}))
	t.Cleanup(server.Close)
	c := New(server.URL, "1.0")
	c.limiter.SetLimit(rate.Inf)
	return c, &asked
}

func TestEvents(t *testing.T) {
	relation := func(kind, artist string) string {
		return `{"type":"` + kind + `","artist":{"id":"` + artist + `"}}`
	}
	event := func(id, begin, more string, relations ...string) string {
		return fmt.Sprintf(`{"id":"%s","name":"Night %s","life-span":{"begin":"%s"}%s,"relations":[%s]}`, id, id, begin, more, strings.Join(relations, ","))
	}
	hall := `{"type":"held at","place":{"id":"` + hallMBID + `","name":"Nebelhalle"}}`
	body := `{"count":4,"events":[` + strings.Join([]string{
		event("e1", "2027-03-01", `,"time":"20:00:00","cancelled":true`, relation("main performer", annMBID), relation("support act", boMBID), hall),
		event("e2", "2027-04", "", relation("main performer", annMBID)),
		event("e3", "2027-05-01", "", relation("composer", annMBID), hall),
		event("e4", "2027-06-01", "", relation("guest performer", "99999999-9999-9999-9999-999999999999")),
	}, ",") + `]}`
	c, asked := asking(t, func(*http.Request) string { return body })

	got, err := c.Events(context.Background(), []string{annMBID, boMBID}, time.Date(2027, 1, 2, 15, 0, 0, 0, time.UTC))
	venue := model.Venue{ID: hallMBID, Name: "Nebelhalle"}
	one := model.Concert{Source: model.ServiceMusicBrainz, ID: "e1", Artist: annMBID, Title: "Night e1", Date: "2027-03-01", Time: "20:00",
		Status: model.ConcertCancelled, Venue: venue, URL: "https://musicbrainz.org/event/e1"}
	two := one
	two.Artist = boMBID
	if err != nil || !reflect.DeepEqual(got, []model.Concert{one, two}) {
		t.Errorf("%+v %v", got, err)
	}

	r := (*asked)[0]
	want := "(arid:" + annMBID + " OR arid:" + boMBID + ") AND begin:[2027-01-02 TO *]"
	if r.URL.Path != "/event" || r.URL.Query().Get("query") != want || r.URL.Query().Get("limit") != "100" || len(*asked) != 1 {
		t.Error(r.URL, len(*asked))
	}
}

// Further pages are read by their offset, up to a limit.
func TestEventPages(t *testing.T) {
	c, asked := asking(t, func(*http.Request) string { return `{"count":100000,"events":[{"id":"x"}]}` })
	if _, err := c.Events(context.Background(), []string{annMBID}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if len(*asked) != eventPages || (*asked)[1].URL.Query().Get("offset") != "100" {
		t.Error(len(*asked))
	}
}

func TestEventsBadID(t *testing.T) {
	c, asked := asking(t, func(*http.Request) string { return `{}` })
	if _, err := c.Events(context.Background(), []string{"x) OR arid:*"}, time.Now()); err == nil || len(*asked) > 0 {
		t.Error(err)
	}
	if got, err := c.Events(context.Background(), nil, time.Now()); err != nil || got != nil || len(*asked) > 0 {
		t.Error(got, err)
	}
}

// Places come in bundles; coordinates as text or number.
func TestPlaces(t *testing.T) {
	c, asked := asking(t, func(r *http.Request) string {
		if r.URL.Query().Get("query") != "pid:"+hallMBID+" OR pid:"+boMBID {
			return `{"places":[]}`
		}
		return `{"places":[{"id":"` + hallMBID + `","name":"Nebelhalle","coordinates":{"latitude":"10.5","longitude":20.25},"area":{"name":"Musterstadt"}},
			{"id":"` + boMBID + `","name":"Keller"}]}`
	})
	got, err := c.Places(context.Background(), []string{hallMBID, boMBID})
	want := []model.Venue{{ID: hallMBID, Name: "Nebelhalle", City: "Musterstadt", At: &model.Point{Lat: 10.5, Lon: 20.25}},
		{ID: boMBID, Name: "Keller"}}
	if err != nil || !reflect.DeepEqual(got, want) || len(*asked) != 1 || (*asked)[0].URL.Path != "/place" {
		t.Errorf("%+v %v", got, err)
	}

	var many []string
	for i := range 90 {
		many = append(many, fmt.Sprintf("44444444-4444-4444-4444-%012d", i))
	}
	*asked = nil
	if _, err := c.Places(context.Background(), many); err != nil || len(*asked) != 3 {
		t.Error(len(*asked), err)
	}
}

// What is no day or time does not get in.
func TestEventBadValues(t *testing.T) {
	event := func(id, begin, clock string) string {
		return fmt.Sprintf(`{"id":"%s","time":"%s","life-span":{"begin":"%s"},"relations":[{"type":"main performer","artist":{"id":"%s"}}]}`, id, clock, begin, annMBID)
	}
	body := `{"count":2,"events":[` + event("e1", "2027-02-30", "") + "," + event("e2", "2027-03-01", "ab:cd") + `]}`
	c, _ := asking(t, func(*http.Request) string { return body })
	got, err := c.Events(context.Background(), []string{annMBID}, time.Now())
	if err != nil || len(got) != 1 || got[0].ID != "e2" || got[0].Time != "" {
		t.Errorf("%+v %v", got, err)
	}
}

// A coordinate that is none costs that place its position, not the answer.
func TestPlaceBadValues(t *testing.T) {
	place := func(name, lat string) string {
		return `{"id":"` + name + `","name":"` + name + `","coordinates":{"latitude":` + lat + `,"longitude":"1"}}`
	}
	body := `{"places":[` + strings.Join([]string{place("empty", `""`), place("word", `"north"`), place("far", `"91"`),
		place("null", "null"), place("good", `"10"`)}, ",") + `]}`
	c, _ := asking(t, func(*http.Request) string { return body })
	got, err := c.Places(context.Background(), []string{hallMBID})
	if err != nil || len(got) != 5 {
		t.Fatalf("%+v %v", got, err)
	}
	for _, p := range got {
		if (p.At != nil) != (p.Name == "good") {
			t.Error(p.Name, p.At)
		}
	}
}
