package match

import (
	"testing"

	"kontor/internal/model"
	"kontor/internal/settings"
)

// What the file names goes before the wishes, then status, country, format
// and date; an unknown date comes last.
func TestPrefer(t *testing.T) {
	wanted := settings.PreferRelease{Status: []string{"Official"}, Country: []string{"DE", "XW"}, Format: []string{"CD"}, Date: settings.DateEarliest}
	latest := settings.PreferRelease{Date: settings.DateLatest}
	file := model.Tags{model.TagReleaseID: {"own"}, model.TagBarcode: {"0123"}, model.TagCatalogNumber: {"CAT 1"}}

	for name, c := range map[string]struct {
		file   model.Tags
		wanted settings.PreferRelease
		first  model.Edition
		second model.Edition
	}{
		"release id":     {file, wanted, model.Edition{ID: "own"}, model.Edition{Barcode: "123", Status: "Official"}},
		"barcode":        {file, wanted, model.Edition{Barcode: "123"}, model.Edition{CatalogNumbers: []string{"cat 1"}, Status: "Official"}},
		"catalog number": {file, wanted, model.Edition{CatalogNumbers: []string{"x", "cat 1"}}, model.Edition{Status: "Official"}},
		"status":         {nil, wanted, model.Edition{Status: "Official"}, model.Edition{Status: "Bootleg", Country: "DE"}},
		"country":        {nil, wanted, model.Edition{Country: "DE"}, model.Edition{Country: "XW", Formats: []string{"CD"}}},
		"listed country": {nil, wanted, model.Edition{Country: "XW"}, model.Edition{Country: "JP"}},
		"format family":  {nil, wanted, model.Edition{Formats: []string{"SHM-CD"}}, model.Edition{Formats: []string{"SACD"}, Date: "1990"}},
		"earliest":       {nil, wanted, model.Edition{Date: "2000-05-01"}, model.Edition{Date: "2001"}},
		"the fuller day": {nil, wanted, model.Edition{Date: "2000-05-01"}, model.Edition{Date: "2000"}},
		"dated":          {nil, wanted, model.Edition{Date: "2001"}, model.Edition{}},
		"latest":         {nil, latest, model.Edition{Date: "2001"}, model.Edition{Date: "2000"}},
		"latest dated":   {nil, latest, model.Edition{Date: "2000"}, model.Edition{}},
	} {
		order := Prefer(c.file, c.wanted)
		if order(c.first, c.second) >= 0 || order(c.second, c.first) <= 0 {
			t.Errorf("%s: %d %d", name, order(c.first, c.second), order(c.second, c.first))
		}
	}

	if Prefer(nil, settings.PreferRelease{})(model.Edition{Date: "2000", Country: "DE"}, model.Edition{Date: "2001"}) != 0 {
		t.Error("ordered without a wish")
	}
}
