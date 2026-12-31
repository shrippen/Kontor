package ticketmaster

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"golang.org/x/time/rate"

	"kontor/internal/model"
)

const (
	secret  = "s3cretkey"
	annID   = "11111111-1111-1111-1111-111111111111"
	otherID = "22222222-2222-2222-2222-222222222222"
)

// fake answers each request with what answer says of it.
type fake struct {
	answer func(*http.Request) (int, string, error)
	asked  []*http.Request
}

func (f *fake) RoundTrip(req *http.Request) (*http.Response, error) {
	f.asked = append(f.asked, req)
	status, body, err := f.answer(req)
	if err != nil {
		return nil, err
	}
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
}

func says(status int, body string) *fake {
	return &fake{answer: func(*http.Request) (int, string, error) { return status, body, nil }}
}

func client(f *fake) *Client {
	c := New(&http.Client{Transport: f}, "1.0", secret)
	c.service.Pace(rate.NewLimiter(rate.Inf, 1))
	return c
}

func attractions(items ...string) string {
	return `{"_embedded":{"attractions":[` + strings.Join(items, ",") + `]}}`
}

func entry(id, name, mbid string) string {
	links := ""
	if mbid != "" {
		links = `,"externalLinks":{"musicbrainz":[{"id":"` + mbid + `"}]}`
	}
	return `{"id":"` + id + `","name":"` + name + `"` + links + `}`
}

func TestAttraction(t *testing.T) {
	for name, c := range map[string]struct {
		artist, body, want string
	}{
		"by ID before name":        {"Ann Fog", attractions(entry("A1", "Ann Fog", ""), entry("A2", "Other", annID)), "A2"},
		"by name without ID":       {"Ann Fog", attractions(entry("A1", "ann-FOG", "")), "A1"},
		"namesake with another ID": {"Ann Fog", attractions(entry("A1", "Ann Fog", otherID)), ""},
		"another name":             {"Ann Fog", attractions(entry("A1", "Ann Fog Band", "")), ""},
		"two of the name":          {"Ann Fog", attractions(entry("A1", "Ann Fog", ""), entry("A2", "Ann Fog", "")), ""},
		"one of them has an ID":    {"Ann Fog", attractions(entry("A1", "Ann Fog", ""), entry("A2", "ann fog", otherID)), ""},
		"other script":             {"Туман", attractions(entry("A1", "Дым", ""), entry("A2", "туман", "")), "A2"},
		"empty name":               {"Ann Fog", attractions(entry("A1", "", "")), ""},
		"none":                     {"Ann Fog", `{"page":{"totalPages":0}}`, ""},
	} {
		f := says(200, c.body)
		got, err := client(f).Attraction(context.Background(), model.Artist{ID: annID, Name: c.artist})
		if err != nil || got != c.want {
			t.Errorf("%s: %q %v, want %q", name, got, err, c.want)
		}
		q := f.asked[0].URL.Query()
		if f.asked[0].URL.Host != "app.ticketmaster.com" || f.asked[0].URL.Path != "/discovery/v2/attractions.json" ||
			q.Get("keyword") != c.artist || q.Get("classificationName") != "Music" || q.Get("size") != "50" || q.Get("locale") != "*" || q.Get("apikey") != secret {
			t.Error(name, f.asked[0].URL)
		}
	}
}

const show = `{"id":"E1","name":"Fog Tour","url":"https://example.org/e1",
	"dates":{"start":{"localDate":"2027-03-01","localTime":"20:00:00"},"status":{"code":"rescheduled"}},
	"_embedded":{"venues":[{"name":"Nebelhalle","city":{"name":"Musterstadt"},"country":{"countryCode":"DE"},
		"location":{"latitude":"10.5","longitude":"20.25"}}]}}`

func page(total int, events ...string) string {
	return fmt.Sprintf(`{"_embedded":{"events":[%s]},"page":{"totalPages":%d}}`, strings.Join(events, ","), total)
}

func TestEvents(t *testing.T) {
	bare := `{"id":"E2","name":"Bare","dates":{"start":{"localDate":"2027-04-01"},"status":{"code":"onsale"}},
		"_embedded":{"venues":[{"name":"Keller","location":{"latitude":"0","longitude":"0"}}]}}`
	undated := `{"id":"E3","name":"Some day","dates":{"start":{"dateTBD":true}}}`
	f := says(200, page(1, show, bare, undated))
	got, err := client(f).Events(context.Background(), "A1")
	want := []model.Concert{
		{Source: model.ServiceTicketmaster, ID: "E1", Title: "Fog Tour", Date: "2027-03-01", Time: "20:00", Status: model.ConcertRescheduled,
			Venue: model.Venue{Name: "Nebelhalle", City: "Musterstadt", Country: "DE", At: &model.Point{Lat: 10.5, Lon: 20.25}},
			URL:   "https://example.org/e1"},
		{Source: model.ServiceTicketmaster, ID: "E2", Title: "Bare", Date: "2027-04-01", Venue: model.Venue{Name: "Keller"}},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%+v %v", got, err)
	}
	q := f.asked[0].URL.Query()
	if len(f.asked) != 1 || q.Get("attractionId") != "A1" || q.Get("sort") != "date,asc" || q.Get("size") != "200" || q.Get("page") != "0" || q.Get("locale") != "*" {
		t.Error(f.asked[0].URL)
	}
}

// At most three pages are read.
func TestEventPages(t *testing.T) {
	f := says(200, page(9, show))
	got, err := client(f).Events(context.Background(), "A1")
	if err != nil || len(got) != 3 || len(f.asked) != 3 || f.asked[2].URL.Query().Get("page") != "2" {
		t.Error(len(got), len(f.asked), err)
	}
}

// Whatever fails, the error never names the key.
func TestFails(t *testing.T) {
	dropped := &fake{answer: func(*http.Request) (int, string, error) { return 0, "", errors.New("connection reset") }}
	for name, c := range map[string]struct {
		f    *fake
		want error
	}{
		"limit":    {says(429, ""), model.ErrTooMany},
		"key":      {says(401, `{"fault":{"faultstring":"Invalid ApiKey `+secret+`"}}`), model.ErrKeyRefused},
		"broken":   {says(500, secret), nil},
		"not JSON": {says(200, "<html>"+secret), nil},
		"network":  {dropped, nil},
	} {
		_, searchErr := client(c.f).Attraction(context.Background(), model.Artist{ID: annID, Name: "Ann"})
		_, eventErr := client(c.f).Events(context.Background(), "A1")
		for _, err := range []error{searchErr, eventErr} {
			if err == nil || c.want != nil && !errors.Is(err, c.want) || strings.Contains(err.Error(), secret) {
				t.Errorf("%s: %v", name, err)
			}
		}
	}
}

// No more requests go out in a day than the service allows.
func TestDailyQuota(t *testing.T) {
	f := says(200, `{}`)
	c := client(f)
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	c.now = func() time.Time { return now }
	for range perDay {
		if _, err := c.Events(context.Background(), "A1"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := c.Events(context.Background(), "A1"); !errors.Is(err, model.ErrTooMany) || len(f.asked) != perDay {
		t.Error(err, len(f.asked))
	}
	now = now.Add(24 * time.Hour)
	if _, err := c.Events(context.Background(), "A1"); err != nil {
		t.Error(err)
	}
}

func TestLimit(t *testing.T) {
	if pace, end := New(nil, "1", secret).service.Limits(); pace != perSecond || end != timeout {
		t.Error(pace, end)
	}
}

// What is no day, time or place on earth does not get in.
func TestBadValues(t *testing.T) {
	entry := func(id, date, clock, lat, lon string) string {
		return `{"id":"` + id + `","dates":{"start":{"localDate":"` + date + `","localTime":"` + clock + `"}},
			"_embedded":{"venues":[{"location":{"latitude":"` + lat + `","longitude":"` + lon + `"}}]}}`
	}
	f := says(200, page(1, entry("E1", "2027-13-01", "", "1", "1"), entry("E2", "soon-or-so", "", "1", "1"),
		entry("E3", "2027-03-01", "25:99:00", "NaN", "1"), entry("E4", "2027-03-01", "later", "1", "200"),
		entry("E5", "2027-03-01", "", "91", "1"), entry("E6", "2027-03-01", "", "1", "+Inf")))
	got, err := client(f).Events(context.Background(), "A1")
	if err != nil || len(got) != 4 {
		t.Fatalf("%+v %v", got, err)
	}
	for _, c := range got {
		if c.Time != "" || c.Venue.At != nil {
			t.Errorf("%s: %q %v", c.ID, c.Time, c.Venue.At)
		}
	}
}

// The pages know this error by its words (web/plain.go).
func TestBusyWords(t *testing.T) {
	c := client(says(http.StatusTooManyRequests, ""))
	if _, err := c.Attraction(context.Background(), model.Artist{ID: annID, Name: "Ann"}); err == nil || err.Error() != "ticketmaster search: too many requests" {
		t.Error(err)
	}
	if _, err := c.Events(context.Background(), "A1"); err == nil || err.Error() != "ticketmaster events: too many requests" {
		t.Error(err)
	}
}
