package checks

import (
	"slices"
	"testing"
	"time"

	"kontor/internal/model"
)

func fetched(tracks ...model.Track) model.Folder {
	return model.Folder{Place: model.Place{Root: model.RootStaging, Rel: "7"}, Tracks: tracks}
}

func loadedTrack(name, disc, number string, length time.Duration) model.Track {
	tags := model.Tags{model.TagTrack: {number}}
	if disc != "" {
		tags[model.TagDisc] = []string{disc}
	}
	return model.Track{Place: model.Place{Root: model.RootStaging, Rel: "7/" + name}, Length: length, Tags: tags}
}

func TestDelivery(t *testing.T) {
	one, two := loadedTrack("01.flac", "1", "1", time.Second), loadedTrack("02.flac", "1", "2", time.Second)
	broken := loadedTrack("03.flac", "1", "3", 0)
	broken.Problem = "invalid file"
	for _, c := range []struct {
		name     string
		folder   model.Folder
		damaged  []model.Damaged
		expected int
		want     []model.Flaw
	}{
		{"whole", fetched(one, two), nil, 2, nil},
		{"unknown number", fetched(one), nil, 0, nil},
		{"two CDs", fetched(loadedTrack("CD1/01.flac", "", "1", 1), loadedTrack("CD2/01.flac", "", "1", 1), one, loadedTrack("x.flac", "2", "1", 1)), nil, 4, nil},
		{"nothing", fetched(), nil, 2, []model.Flaw{{Kind: model.FlawNone}}},
		{"short", fetched(one), nil, 2, []model.Flaw{{Kind: model.FlawCount, Number: 1, Expected: 2}}},
		{"empty", fetched(loadedTrack("01.flac", "1", "1", 0)), nil, 1, []model.Flaw{{Kind: model.FlawEmpty, File: "01.flac"}}},
		{"unreadable", fetched(broken), nil, 1, []model.Flaw{{Kind: model.FlawUnreadable, File: "03.flac"}}},
		{"damaged", fetched(one), []model.Damaged{{File: "01.flac", What: model.Cut}}, 1,
			[]model.Flaw{{Kind: model.FlawDamaged, File: "01.flac", Damage: model.Cut}}},
		{"twice", fetched(one, loadedTrack("b.flac", "1", "1", 1)), nil, 2, []model.Flaw{{Kind: model.FlawTwice, File: "b.flac", Number: 1}}},
	} {
		if got := Delivery(c.folder, c.damaged, c.expected); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestOwned(t *testing.T) {
	cards := []model.Card{{Folder: "AC_DC/T.N.T.", Artist: "AC/DC", Title: "T.N.T.", Tracks: 9, Codec: "flac", BitDepth: 16}}
	for _, c := range []struct {
		sought Sought
		want   bool
	}{
		{Sought{Artist: "ac dc", Title: "TNT", Tracks: 9}, true},
		{Sought{Artist: "AC/DC", Title: "T.N.T.", Quality: model.QualityLossy}, true},
		{Sought{Artist: "AC/DC", Title: "T.N.T.", Tracks: 10}, false},
		{Sought{Artist: "AC/DC", Title: "T.N.T.", Quality: model.QualityHiRes}, false},
		{Sought{Artist: "AC/DC", Title: "Powerage"}, false},
	} {
		if _, got := Owned(cards, c.sought); got != c.want {
			t.Errorf("%+v: %v", c.sought, got)
		}
	}
	if SameName("+", "-") {
		t.Error("signs are all the same")
	}
}
