package musicbrainz

import (
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
)

// The fields are those of the page "Seeding/Release Editor"; what is not
// known is not sent, e.g. a day of 2026-12.
func TestSeed(t *testing.T) {
	got := map[string][]string{}
	for _, f := range Seed(model.Draft{
		Title: "Fog & Sea", Artist: "Ann", Kind: "Album", Secondary: []string{"Live"}, Date: "2026-12", Country: "DE", Barcode: model.NoBarcode,
		Label: "Sea", CatalogNumber: "S 1",
		Discs: []model.DraftDisc{{Format: "CD", Tracks: []model.DraftTrack{{Number: "1", Title: "One", Artist: "Bo", Length: 90500 * time.Millisecond}}}, {Format: "DVD"}},
	}, []string{"https://shop.example/1", "https://vgmdb.net/album/2"}, "http://kontor/x?folder=a") {
		got[f.Name] = append(got[f.Name], f.Value)
	}

	for name, want := range map[string]string{
		"name": "Fog & Sea", "status": "official", "type": "Album|Live", "barcode": "none",
		"artist_credit.names.0.name": "Ann", "artist_credit.names.0.artist.name": "Ann",
		"events.0.date.year": "2026", "events.0.date.month": "12", "events.0.country": "DE",
		"labels.0.name": "Sea", "labels.0.catalog_number": "S 1", "urls.0.url": "https://shop.example/1", "urls.1.url": "https://vgmdb.net/album/2",
		"mediums.0.format": "CD", "mediums.1.format": "DVD", "mediums.0.track.0.number": "1", "mediums.0.track.0.name": "One",
		"mediums.0.track.0.length": "90500", "mediums.0.track.0.artist_credit.names.0.name": "Bo",
		"mediums.0.track.0.artist_credit.names.0.artist.name": "Bo", "redirect_uri": "http://kontor/x?folder=a",
	} {
		if strings.Join(got[name], "|") != want {
			t.Errorf("%s: %q, want %q", name, got[name], want)
		}
		delete(got, name)
	}
	if note := got["edit_note"]; len(note) != 1 || !strings.Contains(note[0], "Source: https://shop.example/1\nSource: https://vgmdb.net/album/2\n") {
		t.Errorf("note %q", note)
	}
	delete(got, "edit_note")
	if len(got) != 0 {
		t.Errorf("too much: %v", got)
	}
}
