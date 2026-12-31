// Package ticketmaster asks the Discovery API of Ticketmaster for concerts.
// The key is part of each address, so no error names one (drivers/outside).
//
//	artist ─► /attractions.json ─► ID of the attraction ─► /events.json
package ticketmaster

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"sync"
	"time"

	"kontor/internal/drivers/outside"
	"kontor/internal/model"
	"kontor/internal/wrkit"
)

const (
	address = "https://app.ticketmaster.com/discovery/v2/"
	// perSecond and perDay are what the service gives a key.
	perSecond = 2
	perDay    = 5000
	timeout   = 20 * time.Second
	// maxAnswer is the longest answer read, in bytes: a page of 200 events
	// with their pictures.
	maxAnswer = 8 << 20

	searched = 50  // attractions looked at
	pageSize = 200 // events of a page
	maxPages = 3
)

// ErrBusy means the service takes no more requests for now.
var ErrBusy = errors.New("too many requests")

// Client asks Ticketmaster.
type Client struct {
	service *outside.Client
	key     string
	now     func() time.Time

	mu   sync.Mutex
	day  time.Time // since when sent counts
	sent int
}

// New returns a client; version goes into the User-Agent. A nil http is a
// plain one with a timeout.
func New(client *http.Client, version, key string) *Client {
	rules := outside.Rules{Agent: "kontor/" + version, PerSecond: perSecond, Timeout: timeout, Most: maxAnswer}
	return &Client{service: outside.New(client, rules), key: key, now: time.Now}
}

type attraction struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Links struct {
		MusicBrainz []struct {
			ID string `json:"id"`
		} `json:"musicbrainz"`
	} `json:"externalLinks"`
}

func (a attraction) is(mbid string) bool {
	for _, link := range a.Links.MusicBrainz {
		if link.ID == mbid {
			return true
		}
	}
	return false
}

// Attraction is the service's ID of an artist, "" for none. The one that names
// the MusicBrainz ID counts; else one of the same name that names no ID at all.
func (c *Client) Attraction(ctx context.Context, artist model.Artist) (string, error) {
	var answer struct {
		Embedded struct {
			Attractions []attraction `json:"attractions"`
		} `json:"_embedded"`
	}
	query := url.Values{"keyword": {artist.Name}, "classificationName": {"Music"}, "size": {strconv.Itoa(searched)}}
	if err := c.get(ctx, "attractions.json", query, &answer); err != nil {
		return "", fmt.Errorf("ticketmaster search: %w", err)
	}

	found := answer.Embedded.Attractions
	if i := slices.IndexFunc(found, func(a attraction) bool { return a.is(artist.ID) }); i >= 0 {
		return found[i].ID, nil
	}
	want := wrkit.TitleKey(artist.Name)
	i := slices.IndexFunc(found, func(a attraction) bool {
		return want != "" && len(a.Links.MusicBrainz) == 0 && wrkit.TitleKey(a.Name) == want
	})
	if i < 0 {
		return "", nil
	}
	return found[i].ID, nil
}

type event struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	URL   string `json:"url"`
	Dates struct {
		Start struct {
			Date string `json:"localDate"`
			Time string `json:"localTime"`
		} `json:"start"`
		Status struct {
			Code string `json:"code"`
		} `json:"status"`
	} `json:"dates"`
	Embedded struct {
		Venues []struct {
			Name string `json:"name"`
			City struct {
				Name string `json:"name"`
			} `json:"city"`
			Country struct {
				Code string `json:"countryCode"`
			} `json:"country"`
			Location struct {
				Lat string `json:"latitude"`
				Lon string `json:"longitude"`
			} `json:"location"`
		} `json:"venues"`
	} `json:"_embedded"`
}

// Events lists the coming concerts of an attraction, the soonest first; those
// without a date are left out. The artist of each is left to the caller.
func (c *Client) Events(ctx context.Context, attractionID string) ([]model.Concert, error) {
	var out []model.Concert
	for page := range maxPages {
		var answer struct {
			Embedded struct {
				Events []event `json:"events"`
			} `json:"_embedded"`
			Page struct {
				Total int `json:"totalPages"`
			} `json:"page"`
		}
		query := url.Values{"attractionId": {attractionID}, "sort": {"date,asc"}, "size": {strconv.Itoa(pageSize)}, "page": {strconv.Itoa(page)}}
		if err := c.get(ctx, "events.json", query, &answer); err != nil {
			return nil, fmt.Errorf("ticketmaster events: %w", err)
		}
		for _, e := range answer.Embedded.Events {
			if len(e.Dates.Start.Date) == len(model.DateFormat) {
				out = append(out, e.concert())
			}
		}
		if page+1 >= answer.Page.Total {
			break
		}
	}
	return out, nil
}

func (e event) concert() model.Concert {
	out := model.Concert{Source: model.ServiceTicketmaster, ID: e.ID, Title: e.Name, Date: e.Dates.Start.Date, URL: e.URL}
	if at := e.Dates.Start.Time; len(at) >= len("20:00") {
		out.Time = at[:len("20:00")]
	}
	switch code := model.ConcertStatus(e.Dates.Status.Code); code {
	case model.ConcertCancelled, model.ConcertPostponed, model.ConcertRescheduled:
		out.Status = code
	}
	if len(e.Embedded.Venues) == 0 {
		return out
	}
	v := e.Embedded.Venues[0]
	out.Venue = model.Venue{Name: v.Name, City: v.City.Name, Country: v.Country.Code, At: point(v.Location.Lat, v.Location.Lon)}
	return out
}

// point reads coordinates; nil for none. 0/0 lies in the sea: the service
// sends it for a venue it has not placed.
func point(lat, lon string) *model.Point {
	a, errA := strconv.ParseFloat(lat, 64)
	b, errB := strconv.ParseFloat(lon, 64)
	if errA != nil || errB != nil || a == 0 && b == 0 {
		return nil
	}
	return &model.Point{Lat: a, Lon: b}
}

// spend counts a request against the day's quota.
func (c *Client) spend() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if now := c.now(); now.Sub(c.day) >= 24*time.Hour {
		c.day, c.sent = now, 0
	}
	if c.sent >= perDay {
		return false
	}
	c.sent++
	return true
}

func (c *Client) get(ctx context.Context, path string, query url.Values, into any) error {
	if !c.spend() {
		return ErrBusy
	}
	query.Set("apikey", c.key)
	data, status, err := c.service.Get(ctx, address+path+"?"+query.Encode(), nil)
	switch {
	case err != nil:
		return err
	case status == http.StatusTooManyRequests:
		return ErrBusy
	case status == http.StatusUnauthorized:
		return model.ErrKeyRefused
	case status != http.StatusOK:
		return fmt.Errorf("status %d", status)
	}
	// The cause may quote the answer, which may quote the key.
	if json.Unmarshal(data, into) != nil {
		return errors.New("an answer that is no JSON as expected")
	}
	return nil
}
