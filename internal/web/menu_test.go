package web

import (
	"slices"
	"testing"

	"kontor/internal/i18n"
	"kontor/internal/model"
	"kontor/internal/services/menu"
)

// Every page lies under an entry of the menu, and only one is marked.
func TestMenuOf(t *testing.T) {
	for page := range parse() {
		entry, ok := menuOf[page]
		if !ok {
			t.Errorf("%s lies under no entry", page)
		}
		var on []string
		for _, item := range (view{Page: page, Books: []string{"Novels"}}).Items() {
			if item.On {
				on = append(on, item.Text)
			}
		}
		if want := slices.DeleteFunc([]string{string(entry)}, func(s string) bool { return s == "" }); !slices.Equal(on, want) {
			t.Errorf("%s marks %q, want %q", page, on, want)
		}
	}
	for page := range menuOf {
		if parse()[page] == nil {
			t.Errorf("there is no page %s", page)
		}
	}
}

// A phone's bar and its "more" hold every entry once, with or without audiobooks.
func TestMenuPhone(t *testing.T) {
	for want, shelves := range map[int][]string{8: nil, 9: {"Novels", "Plays"}} {
		v := view{Page: "regal", Books: shelves, Menu: menu.Counts{Inbox: model.Count{All: 6}, News: model.Count{All: 4}, Upkeep: model.Count{All: 45}}}
		all := v.Items()
		if len(all) != want || !slices.Equal(slices.Concat(v.BarItems(), v.MoreItems()), all) {
			t.Errorf("%d entries, want %d, all of them on a phone", len(all), want)
		}
		upkeep := view{Page: "ordner", Books: shelves}
		if v.MoreOn() || !upkeep.MoreOn() {
			t.Error("more is marked for the shelf, or not for maintenance")
		}
		counts := map[string]int{}
		for _, item := range all {
			counts[item.Text] = item.Count
		}
		if counts["nav.inbox"] != 6 || counts["nav.news"] != 4 || counts["nav.upkeep"] != 45 || counts["nav.shelf"]+counts["nav.library"]+counts["nav.history"] != 0 {
			t.Errorf("counts %v", counts)
		}
	}
}

func TestMoved(t *testing.T) {
	for _, c := range []struct {
		from, to string
		want     move
	}{
		{"library:Ann/Fog/1.flac", "library:Ann/[1994] Fog/1.flac", move{"Ann/Fog/1.flac", "Ann/", "[1994] Fog/1.flac"}},
		{"library:Ann/Fog/a.m4b", "library:Ann/Fog/b.m4b", move{"Ann/Fog/a.m4b", "Ann/Fog/", "b.m4b"}},
		{"library:Ann/Fog", "library:Ann/Fogs", move{"Ann/Fog", "Ann/", "Fogs"}},
		{"inbox:auto/fog/1.flac", "library:Ann/Fog/01.flac", move{"Eingang/auto/fog/1.flac", "", "Ann/Fog/01.flac"}},
		{"library:Ann/Fog: Two/1.flac", "trash:3/Ann/Fog: Two/1.flac", move{"Ann/Fog: Two/1.flac", "", "Papierkorb/3/Ann/Fog: Two/1.flac"}},
		{"", "library:Ann/Fog/cover.jpg", move{New: "Ann/Fog/cover.jpg"}},
		// "ö" as two characters, as macOS writes it, names the same folder.
		{"library:Bjo\u0308/[2001] Fog", "library:Bj\u00f6/Fog", move{"Bjo\u0308/[2001] Fog", "Bj\u00f6/", "Fog"}},
	} {
		if got := moved(i18n.German, c.from, c.to); got != c.want {
			t.Errorf("%s to %s: %+v, want %+v", c.from, c.to, got, c.want)
		}
	}
	for folder, want := range map[string]string{"auto/Fog": "Eingang/auto/Fog", "inbox/preview/Fog": "Eingang/preview/Fog"} {
		if got := inboxFolder(i18n.German, folder); got != want {
			t.Errorf("%s is %s, want %s", folder, got, want)
		}
	}
}
