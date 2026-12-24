package musicbrainz

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"kontor/internal/model"
)

const (
	// SeedURL takes a filled in form and shows it in the release editor. Only
	// the owner's click there enters anything (H-09).
	SeedURL = "https://musicbrainz.org/release/add"
	// ReturnedID is what MusicBrainz adds to the address it leads back to.
	ReturnedID = "release_mbid"

	statusOfficial = "official"
)

// Seed writes a draft as the fields of the release editor's form,
// https://musicbrainz.org/doc/Development/Seeding/Release_Editor. pages
// are where the album and its data come from; back is where the owner is led after
// entering it.
func Seed(d model.Draft, pages []string, back string) []model.SeedField {
	form := &seed{}
	form.add("name", d.Title)
	form.add("comment", d.Comment)
	form.add("status", statusOfficial)
	form.add("type", d.Kind)
	for _, kind := range d.Secondary {
		form.add("type", kind)
	}
	form.add("barcode", d.Barcode)
	form.artist("", d.Artist)

	// The date as far as it is known: 2026-12-23, 2026-12 or 2026.
	parts := strings.Split(d.Date, "-")
	for i, name := range []string{"year", "month", "day"} {
		if i < len(parts) {
			form.add("events.0.date."+name, parts[i])
		}
	}
	form.add("events.0.country", d.Country)
	form.add("labels.0.name", d.Label)
	form.add("labels.0.catalog_number", d.CatalogNumber)
	for i, page := range pages {
		form.add("urls."+strconv.Itoa(i)+".url", page)
	}

	for i, disc := range d.Discs {
		medium := "mediums." + strconv.Itoa(i) + "."
		form.add(medium+"format", disc.Format)
		form.add(medium+"name", disc.Title)
		for j, track := range disc.Tracks {
			at := medium + "track." + strconv.Itoa(j) + "."
			form.add(at+"number", track.Number)
			form.add(at+"name", track.Title)
			form.artist(at, track.Artist)
			if track.Length > 0 {
				form.add(at+"length", strconv.FormatInt(track.Length.Milliseconds(), 10))
			}
		}
	}

	form.add(NoteField, note(pages))
	form.add("redirect_uri", back)
	return form.fields
}

// NoteField holds what other editors read of the entry.
const NoteField = "edit_note"

// note tells other editors where the entry comes from (H-07).
func note(pages []string) string {
	var out strings.Builder
	for _, page := range pages {
		out.WriteString("Source: " + page + "\n")
	}
	return out.String() + "Track lengths from the audio files. Filled in with Kontor."
}

// seed gathers the fields that have a value.
type seed struct{ fields []model.SeedField }

func (s *seed) add(name, value string) {
	if value != "" {
		s.fields = append(s.fields, model.SeedField{Name: name, Value: value})
	}
}

// artist adds a credit as one name; the owner picks or parts it in the
// editor, which looks the name up.
func (s *seed) artist(at, name string) {
	s.add(at+"artist_credit.names.0.name", name)
	s.add(at+"artist_credit.names.0.artist.name", name)
}

// ByBarcode finds the releases with a barcode of digits (H-06).
func (c *Client) ByBarcode(ctx context.Context, barcode string) ([]model.Candidate, error) {
	values := url.Values{"query": {"barcode:" + phrase(barcode)}, "limit": {strconv.Itoa(searchLimit)}, "fmt": {"json"}}
	data, err := c.get(ctx, c.base+"/release?"+values.Encode())
	if err != nil {
		return nil, fmt.Errorf("search barcode %s: %w", barcode, err)
	}
	return candidates(data)
}
