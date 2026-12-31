package checks

import (
	"testing"

	"kontor/internal/model"
)

func TestTitled(t *testing.T) {
	work := func(title, date string) model.Work {
		return model.Work{Group: model.ReleaseGroup{Title: title, FirstDate: date}}
	}
	sections := []model.Section{
		{Kind: model.KindAlbum, Works: []model.Work{work("Weezer", "1994-05-10"), work("Weezer", "2001"), work("Weezer", "2008"), work("Fog", "1999"), work("Sea", "2003")}},
		{Kind: "Single", Works: []model.Work{work("Fog", "1999")}},
	}
	for name, c := range map[string]struct {
		album model.Card
		want  string // the date of the work found
	}{
		"of its year":           {model.Card{Title: "Weezer (Blue Album)", Year: 1994}, "1994-05-10"},
		"no year, several":      {model.Card{Title: "Weezer"}, ""},
		"none of its year":      {model.Card{Title: "Weezer", Year: 2020}, ""},
		"album before single":   {model.Card{Title: "Fog", Year: 1999}, "1999"},
		"one, later remastered": {model.Card{Title: "sea (Remastered)", Year: 2020}, "2003"},
	} {
		c.album.Folder = "A/One"
		got, n := Titled(sections, []model.Card{c.album})
		date := ""
		for _, section := range got {
			for _, w := range section.Works {
				if w.Folder != "" {
					date += w.Group.FirstDate
				}
			}
		}
		if date != c.want || (n == 1) != (c.want != "") {
			t.Errorf("%s: %q, %d; want %q", name, date, n, c.want)
		}
	}

	dateless := []model.Section{{Works: []model.Work{{Group: model.ReleaseGroup{Title: "Fog"}, Dateless: true}}}}
	if _, n := Titled(dateless, []model.Card{{Folder: "A", Title: "Fog"}}); n != 0 {
		t.Error("a work the news ask about cannot be hidden any more")
	}
}
