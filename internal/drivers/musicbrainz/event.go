package musicbrainz

// Announced concerts (#378): a search for events of artists, and one for the
// places they are held at, as an event names its place without coordinates.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"kontor/internal/model"
)

const (
	// eventPages ends a list of events that does not end.
	eventPages = 10
	// placeBundle is how many places one request asks for: an address has a
	// limit too.
	placeBundle = 40
	eventURL    = "https://musicbrainz.org/event/"
	heldAt      = "held at"
)

// performing are the relations of artists who are on stage; a composer whose
// works are played or a host is not why to go there.
var performing = []string{"main performer", "support act", "guest performer", "orchestra", "conductor"}

type foundEvent struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Cancelled bool   `json:"cancelled"`
	Time      string `json:"time"`
	LifeSpan  struct {
		Begin string `json:"begin"`
	} `json:"life-span"`
	Relations []struct {
		Type   string `json:"type"`
		Artist struct {
			ID string `json:"id"`
		} `json:"artist"`
		Place struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"place"`
	} `json:"relations"`
}

// Events lists the events from a day on at which one of the artists performs,
// once for each of them. One without a full date is left out. The venue has
// ID and name only, see Places.
func (c *Client) Events(ctx context.Context, artistIDs []string, from time.Time) ([]model.Concert, error) {
	if len(artistIDs) == 0 {
		return nil, nil
	}
	terms, err := fieldTerms("arid", artistIDs)
	if err != nil {
		return nil, err
	}
	query := "(" + terms + ") AND begin:[" + from.Format(model.DateFormat) + " TO *]"

	var out []model.Concert
	for page := range eventPages {
		var answer struct {
			Count  int          `json:"count"`
			Events []foundEvent `json:"events"`
		}
		values := url.Values{"query": {query}, "limit": {strconv.Itoa(pageSize)}, "offset": {strconv.Itoa(page * pageSize)}, "fmt": {"json"}}
		if err := c.search(ctx, "/event", values, &answer); err != nil {
			return nil, fmt.Errorf("search events: %w", err)
		}
		for _, e := range answer.Events {
			out = append(out, e.concerts(artistIDs)...)
		}
		if (page+1)*pageSize >= answer.Count {
			break
		}
	}
	return out, nil
}

// concerts is the event once for each of the asked who performs there.
func (e foundEvent) concerts(asked []string) []model.Concert {
	if !model.IsDay(e.LifeSpan.Begin) {
		return nil
	}
	one := model.Concert{Source: model.ServiceMusicBrainz, ID: e.ID, Title: e.Name, Date: e.LifeSpan.Begin, URL: eventURL + e.ID}
	one.Time = model.ClockOf(e.Time)
	if e.Cancelled {
		one.Status = model.ConcertCancelled
	}
	var artists []string
	for _, r := range e.Relations {
		if r.Type == heldAt {
			one.Venue = model.Venue{ID: r.Place.ID, Name: r.Place.Name}
			continue
		}
		if slices.Contains(performing, r.Type) && slices.Contains(asked, r.Artist.ID) && !slices.Contains(artists, r.Artist.ID) {
			artists = append(artists, r.Artist.ID)
		}
	}

	out := make([]model.Concert, 0, len(artists))
	for _, artist := range artists {
		one.Artist = artist
		out = append(out, one)
	}
	return out
}

// Places tells where places are. One MusicBrainz does not know is missing from
// the answer; one without coordinates has none.
func (c *Client) Places(ctx context.Context, ids []string) ([]model.Venue, error) {
	var out []model.Venue
	for bundle := range slices.Chunk(ids, placeBundle) {
		query, err := fieldTerms("pid", bundle)
		if err != nil {
			return nil, err
		}
		var answer struct {
			Places []struct {
				ID          string `json:"id"`
				Name        string `json:"name"`
				Coordinates *struct {
					// Text in a search, numbers elsewhere; taken as sent, so
					// that one that is neither costs this place alone.
					Lat json.RawMessage `json:"latitude"`
					Lon json.RawMessage `json:"longitude"`
				} `json:"coordinates"`
				Area struct {
					Name string `json:"name"`
				} `json:"area"`
			} `json:"places"`
		}
		values := url.Values{"query": {query}, "limit": {strconv.Itoa(pageSize)}, "fmt": {"json"}}
		if err := c.search(ctx, "/place", values, &answer); err != nil {
			return nil, fmt.Errorf("search places: %w", err)
		}
		for _, p := range answer.Places {
			venue := model.Venue{ID: p.ID, Name: p.Name, City: p.Area.Name}
			if at := p.Coordinates; at != nil {
				unquoted := func(raw json.RawMessage) string { return strings.Trim(string(raw), `"`) }
				venue.At = model.PointOf(unquoted(at.Lat), unquoted(at.Lon))
			}
			out = append(out, venue)
		}
	}
	return out, nil
}

// fieldTerms is "arid:A OR arid:B"; only IDs go into a query.
func fieldTerms(field string, ids []string) (string, error) {
	terms := make([]string, len(ids))
	for i, id := range ids {
		if !model.ValidMBID(id) {
			return "", fmt.Errorf("%w: %q", ErrID, id)
		}
		terms[i] = field + ":" + id
	}
	return strings.Join(terms, " OR "), nil
}

// search asks an index and reads the answer into into.
func (c *Client) search(ctx context.Context, path string, values url.Values, into any) error {
	data, err := c.get(ctx, c.base+path+"?"+values.Encode())
	if err != nil {
		return err
	}
	return json.Unmarshal(data, into)
}
