package checks

import (
	"testing"

	"kontor/internal/model"
	"kontor/internal/settings"
	"kontor/internal/wrkit"
)

// Each name counts for itself: beside one that stays in its script, the Latin
// one of another is held back all the same.
func TestHoldOriginalsByName(t *testing.T) {
	release, err := wrkit.ParseRelease([]byte(`{"id":"r","artist-credit":[{"name":"久石譲","joinphrase":" & ","artist":{"id":"joe","name":"久石譲"}},
		{"name":"麻衣","artist":{"id":"mai","name":"麻衣"}}],"media":[{"tracks":[{"position":1,"title":"One"}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		tag     string
		is, now []string
		held    bool
	}{
		"list":            {"ARTISTS", []string{"Joe Hisaishi", "麻衣"}, []string{"久石譲", "麻衣"}, true},
		"joined":          {model.TagArtist, []string{"Joe Hisaishi & 麻衣"}, []string{"久石譲 & 麻衣"}, true},
		"nothing Latin":   {model.TagArtist, []string{"久石"}, []string{"久石譲 & 麻衣"}, false},
		"one added":       {"ARTISTS", []string{"Ann"}, []string{"Ann", "麻衣"}, false},
		"added to joined": {model.TagArtist, []string{"Ann"}, []string{"Ann & 麻衣"}, false},
		"word changes":    {model.TagArtist, []string{"久石譲 feat. 麻衣"}, []string{"久石譲 & 麻衣"}, false},
	} {
		fields := []model.FieldDiff{{Tag: c.tag, Differ: true, Rows: []model.DiffRow{{Is: c.is, Now: c.now}}}}
		HoldOriginals(fields, release, settings.DefaultArtistLanguage())
		if got := fields[0].Rows[0].Held; got != c.held {
			t.Errorf("%s: held %v, want %v", name, got, c.held)
		}
	}
}

// Writers and players have a country too: the rule of it counts for them.
func TestHoldOriginalsRelated(t *testing.T) {
	release, err := wrkit.ParseRelease([]byte(`{"id":"r","media":[{"tracks":[{"position":1,"title":"One","recording":{"relations":[
		{"type":"producer","artist":{"id":"mai","name":"麻衣","country":"JP"}},
		{"type":"performance","work":{"id":"w","relations":[{"type":"composer","artist":{"id":"joe","name":"久石譲","country":"JP"}}]}}]}}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	rules := settings.DefaultArtistLanguage()
	rules.Countries["JP"] = model.NamesOriginal

	for tag, row := range map[string]model.DiffRow{
		"PRODUCER": {Is: []string{"Mai"}, Now: []string{"麻衣"}},
		"COMPOSER": {Is: []string{"Joe Hisaishi"}, Now: []string{"久石譲"}},
	} {
		fields := []model.FieldDiff{{Tag: tag, Differ: true, Rows: []model.DiffRow{row}}}
		HoldOriginals(fields, release, rules)
		if fields[0].Rows[0].Held {
			t.Errorf("%s: held, but the owner wants the original", tag)
		}
	}
}
