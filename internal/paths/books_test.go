package paths

import (
	"errors"
	"os"
	"strings"
	"testing"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"kontor/internal/model"
	"kontor/internal/settings"
)

// exampleBooks is the rules for audiobooks as they stand in
// kontor.example.yaml, behind "# ".
func exampleBooks(t *testing.T) *Rules {
	t.Helper()
	data, err := os.ReadFile("../../kontor.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	_, text, found := strings.Cut(string(data), "\n# libraries:\n")
	text, _, _ = strings.Cut(text, "\n\n")
	if !found {
		t.Fatal("no libraries in the example")
	}
	var set settings.Settings
	if err := yaml.Unmarshal([]byte("libraries:\n"+strings.ReplaceAll("\n"+text, "\n#", "\n")), &set); err != nil {
		t.Fatal(err)
	}
	rules, err := NewBooks(set.Libraries[0].Paths)
	if err != nil {
		t.Fatal(err)
	}
	return rules
}

// The folders of the example are those of G-05.
func TestBook(t *testing.T) {
	book := func(author, narrator, series, part, title, date string) model.Tags {
		return model.Tags{"ARTIST": {author}, "COMPOSER": {narrator}, "SERIES": {series}, "SERIES-PART": {part}, "ALBUM": {title}, "DATE": {date}}
	}
	for name, c := range map[string]struct {
		tags model.Tags
		want string
	}{
		"series":         {book("Ann Lee", "Bob Ray", "Fog", "1", "Dawn", "2020"), "Ann Lee/Fog/Band 1 - 2020 - Dawn {Bob Ray}/Dawn.m4b"},
		"between":        {book("Ann Lee", "Bob Ray", "Fog", "2.5", "Noon", "2020-05-01"), "Ann Lee/Fog/Band 2.5 - 2020 - Noon {Bob Ray}/Noon.m4b"},
		"several parts":  {book("Ann Lee", "Bob Ray", "Fog", "1-3", "All", "2020"), "Ann Lee/Fog/Band 1-3 - 2020 - All {Bob Ray}/All.m4b"},
		"part 0":         {book("Ann Lee", "Bob Ray", "Fog", "0", "Night", "2020"), "Ann Lee/Fog/Band 0 - 2020 - Night {Bob Ray}/Night.m4b"},
		"no part":        {book("Ann Lee", "Bob Ray", "Fog", "", "Dusk", "2020"), "Ann Lee/Fog/2020 - Dusk {Bob Ray}/Dusk.m4b"},
		"no series":      {book("Ann Lee", "Bob Ray", "", "", "Sea", "2019"), "Ann Lee/2019 - Sea {Bob Ray}/Sea.m4b"},
		"several people": {book("Ann Lee; Cy Orr", "Bob Ray; Di Fox", "", "", "Sea", "2019"), "Ann Lee, Cy Orr/2019 - Sea {Bob Ray, Di Fox}/Sea.m4b"},
		"little known":   {book("Ann Lee", "", "", "", "Sea", ""), "Ann Lee/Sea/Sea.m4b"},
		"signs":          {book("A/B Müller Jr.", "É?", "Who: Me?", "1", `...What "now"\*. `, "2019"), "A_B Müller Jr_/Who_ Me_/Band 1 - 2019 - ...What _now___.  {É_}/_..What _now___..m4b"},
		"braces":         {book("Ann", "Bob", "", "", "50% {off} $5, a", "2019"), "Ann/2019 - 50% {off} $5, a {Bob}/50% {off} $5, a.m4b"},
	} {
		if got, err := exampleBooks(t).Track(c.tags, ".m4b"); err != nil || got != c.want {
			t.Errorf("%s:\n got %q %v\nwant %q", name, got, err, c.want)
		}
	}
}

// A radio play with a large cast and a long title still gives names a file
// system takes, and the title stays in front.
func TestBookCutsLongNames(t *testing.T) {
	tags := model.Tags{"ARTIST": {strings.Repeat("Ann Lee; ", 60) + "Bob"}, "COMPOSER": {strings.Repeat("Zoë Fuß; ", 60) + "Cy"},
		"ALBUM": {"Sea"}, "SERIES": {strings.Repeat("ß ", 150)}, "SERIES-PART": {"1"}, "DATE": {"2019"}}
	got, err := exampleBooks(t).Track(tags, ".m4b")
	if err != nil {
		t.Fatal(err)
	}
	names := strings.Split(got, "/")
	for _, name := range names {
		if len(name) > defaultMaxName || strings.TrimSpace(name) != name || !utf8.ValidString(name) {
			t.Errorf("%d bytes: %q", len(name), name)
		}
	}
	if len(names) != 4 || !strings.HasPrefix(names[2], "Band 1 - 2019 - Sea {Zoë") || names[3] != "Sea.m4b" {
		t.Errorf("got %q", got)
	}
}

func TestBookNeedsTags(t *testing.T) {
	for _, tags := range []model.Tags{{"ALBUM": {"Sea"}}, {"ARTIST": {"Ann"}}} {
		if got, err := exampleBooks(t).Track(tags, ".m4b"); !errors.Is(err, ErrTags) {
			t.Errorf("got %q %v", got, err)
		}
	}
}

// Each kind of library has its own fields.
func TestNewBooksRefuses(t *testing.T) {
	for _, path := range []string{"", "$albumartist/$title", "$author/%aunique{author title,year}/$title", "$author/%if{$series}/$title", "$title", "$author/{$narrator/%if{$part,x/$title"} {
		if _, err := NewBooks(settings.Paths{Rules: []settings.PathRule{{Path: path}}}); !errors.Is(err, ErrRule) {
			t.Errorf("%q: %v", path, err)
		}
	}
	if _, err := NewBooks(settings.Paths{}); !errors.Is(err, ErrRule) || !strings.Contains(err.Error(), "kontor.example.yaml") {
		t.Errorf("no rules: %v", err)
	}
	if _, err := New(settings.Paths{Rules: []settings.PathRule{{Path: "$author/$title"}}}); !errors.Is(err, ErrRule) {
		t.Errorf("a book's field for the music: %v", err)
	}
}

// A rule may name the subtitle and the publisher.
func TestBookPublisher(t *testing.T) {
	rules, err := NewBooks(settings.Paths{Rules: []settings.PathRule{{Path: "$publisher/$title - $subtitle"}}})
	if err != nil {
		t.Fatal(err)
	}
	tags := model.Tags{"ARTIST": {"Ann"}, "ALBUM": {"Fog"}, "SUBTITLE": {"A Novel"}, "PUBLISHER": {"House"}}
	if got, err := rules.Track(tags, ".m4b"); err != nil || got != "House/Fog - A Novel.m4b" {
		t.Errorf("%q %v", got, err)
	}
}
