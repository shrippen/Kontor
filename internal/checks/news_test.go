package checks

import (
	"reflect"
	"strings"
	"testing"

	"kontor/internal/model"
)

func group(id, date, kind string, secondary ...string) model.ReleaseGroup {
	return model.ReleaseGroup{ID: id, Title: id, Type: kind, Secondary: secondary, FirstDate: date}
}

func ids(news []model.News) string {
	var out []string
	for _, n := range news {
		out = append(out, n.Group.ID)
	}
	return strings.Join(out, " ")
}

// From since on is new; a year or month without a day counts in that of
// since; the future is announced.
func TestNewsDates(t *testing.T) {
	groups := map[string][]model.ReleaseGroup{"a": {
		group("none", "", "Album"),
		group("yearBefore", "2025", "Album"),
		group("yearSame", "2026", "Album"),
		group("monthBefore", "2026-05", "Album"),
		group("monthSame", "2026-06", "Album"),
		group("dayBefore", "2026-06-14", "Album"),
		group("daySame", "2026-06-15", "Album"),
		group("today", "2026-12-23", "Album"),
		group("tomorrow", "2026-12-24", "Album"),
		group("nextMonth", "2027-01", "Album"),
		group("nextYear", "2027", "Album"),
	}}
	watched := []model.Watched{{ID: "a", Name: "Ann", Since: "2026-06-15", Kinds: []string{model.KindAlbum}}}

	fresh, announced := News(watched, groups, Known{Today: "2026-12-23"})
	if got := ids(fresh); got != "today daySame monthSame yearSame" {
		t.Errorf("fresh: %s", got)
	}
	if got := ids(announced); got != "tomorrow nextYear nextMonth" && got != "tomorrow nextMonth nextYear" {
		t.Errorf("announced: %s", got)
	}
}

// Every kind of a release must be wanted; owned and hidden never show; one
// of two watched artists comes once.
func TestNewsKindsAndArtists(t *testing.T) {
	groups := map[string][]model.ReleaseGroup{
		"a": {group("album", "2026-02", "Album"), group("live", "2026-02", "Album", "Live"), group("demo", "2026-02", "Album", "Demo"),
			group("single", "2026-02", "Single"), group("owned", "2026-02", "Album"), group("hidden", "2026-02", "Album"), group("shared", "2026-03", "EP")},
		"b": {group("shared", "2026-03", "EP"), group("live", "2026-02", "Album", "Live")},
	}
	watched := []model.Watched{
		{ID: "a", Name: "Ann", Since: "2026-01-01", Kinds: []string{model.KindAlbum, model.KindEP}},
		{ID: "b", Name: "Bo", Since: "2026-01-01", Kinds: []string{model.KindAlbum, model.KindEP, model.KindLive}},
	}

	fresh, _ := News(watched, groups, Known{Today: "2026-12-23", Owned: map[string]string{"owned": "x"}, Hidden: map[string]bool{"hidden": true}})
	if got := ids(fresh); got != "shared live album" {
		t.Fatalf("fresh: %s", got)
	}
	if !reflect.DeepEqual(fresh[0].Artists, []string{"Ann", "Bo"}) || !reflect.DeepEqual(fresh[1].Artists, []string{"Bo"}) {
		t.Errorf("artists: %v, %v", fresh[0].Artists, fresh[1].Artists)
	}
}

// Of two watched artists the one that fetches at once decides.
func TestNewsBy(t *testing.T) {
	kinds := []string{model.KindAlbum}
	groups := map[string][]model.ReleaseGroup{"a": {group("shared", "2026", "Album"), group("own", "2026", "Album")}, "b": {group("shared", "2026", "Album")}}
	watched := []model.Watched{
		{ID: "a", Since: "2026-01-01", Kinds: kinds, Mode: model.WatchTell},
		{ID: "b", Since: "2026-01-01", Kinds: kinds, Mode: model.WatchFetch},
	}

	fresh, _ := News(watched, groups, Known{Today: "2026-12-23", Got: map[string]model.DownloadState{"own": model.DownloadDone}})
	by := map[string]string{}
	for _, n := range fresh {
		by[n.Group.ID] = n.By.ID
		if (n.Got != "") != (n.Group.ID == "own") {
			t.Errorf("%s: fetched %v", n.Group.ID, n.Got)
		}
	}
	if by["shared"] != "b" || by["own"] != "a" {
		t.Errorf("%v", by)
	}
}

func TestDiscography(t *testing.T) {
	sections, have := Discography([]model.ReleaseGroup{
		group("old", "2001", "Album"), group("new", "2020", "Album"), group("live", "2010", "Album", "Live"),
		group("single", "2012", "Single"), group("untyped", "2012", ""),
	}, Known{Owned: map[string]string{"old": "Ann/Old"}, Got: map[string]model.DownloadState{"new": model.DownloadDone}})

	var got []string
	for _, s := range sections {
		var titles []string
		for _, w := range s.Works {
			titles = append(titles, w.Group.ID+":"+w.Folder)
			if (w.Got != "") != (w.Group.ID == "new") {
				t.Errorf("%s: fetched %v", w.Group.ID, w.Got)
			}
		}
		got = append(got, s.Kind+"="+strings.Join(titles, ","))
	}
	want := []string{"Album=new:,old:Ann/Old", "Single=single:", "=untyped:", "Album · Live=live:"}
	if have != 1 || !reflect.DeepEqual(got, want) {
		t.Errorf("%d %q", have, got)
	}
}

// Only a day that is sure lets a release be fetched by itself: a bare month
// or year must be over, and must not have begun before the artist's day.
func TestNewsOut(t *testing.T) {
	watched := []model.Watched{{ID: "a", Since: "2026-11-10", Kinds: []string{model.KindAlbum}}}
	dates := map[string]bool{"2026-12-23": true, "2026-11-10": true, "2026-12": false, "2026-11": false, "2026": false}
	groups := map[string][]model.ReleaseGroup{}
	for date := range dates {
		groups["a"] = append(groups["a"], model.ReleaseGroup{ID: date, Type: model.KindAlbum, FirstDate: date})
	}

	fresh, _ := News(watched, groups, Known{Today: "2026-12-23"})
	if len(fresh) != len(dates) {
		t.Errorf("%d told", len(fresh))
	}
	for _, n := range fresh {
		if n.Out != dates[n.Group.FirstDate] {
			t.Errorf("%s: %v", n.Group.FirstDate, n.Out)
		}
	}
	fresh, _ = News(watched, groups, Known{Today: "2027-01-01"})
	for _, n := range fresh {
		if want := dates[n.Group.FirstDate] || n.Group.FirstDate == "2026-12"; n.Out != want {
			t.Errorf("a year later, %s: %v", n.Group.FirstDate, n.Out)
		}
	}
}

// What may not be out yet waits with the announced, soonest first.
func TestHold(t *testing.T) {
	news := func(dates ...string) (out []model.News) {
		for _, date := range dates {
			out = append(out, model.News{Group: model.ReleaseGroup{ID: date, FirstDate: date}})
		}
		return out
	}
	fresh, soon := Hold(news("2026-12-23", "2026-12", "2026-11", "2026", "2025"), news("2026-12-24"), "2026-12-23")
	if want := news("2026-12-23", "2026-11", "2025"); !reflect.DeepEqual(fresh, want) {
		t.Errorf("out %+v", fresh)
	}
	if want := news("2026", "2026-12", "2026-12-24"); !reflect.DeepEqual(soon, want) {
		t.Errorf("soon %+v", soon)
	}
}

// Of two artists of one release that both fetch, one whose day is sure is
// enough.
func TestNewsOutOfTwo(t *testing.T) {
	artist := func(id, since string) model.Watched {
		return model.Watched{ID: id, Name: id, Since: since, Kinds: []string{model.KindAlbum}, Mode: model.WatchFetch}
	}
	work := []model.ReleaseGroup{{ID: "work", Type: model.KindAlbum, FirstDate: "2026-06"}}
	groups := map[string][]model.ReleaseGroup{"ann": work, "bo": work}
	late, early := artist("ann", "2026-06-20"), artist("bo", "2026-01-01")
	for _, watched := range [][]model.Watched{{late, early}, {early, late}} {
		fresh, _ := News(watched, groups, Known{Today: "2026-12-23"})
		if len(fresh) != 1 || !fresh[0].Out || fresh[0].By.ID != "bo" || len(fresh[0].Artists) != 2 {
			t.Errorf("%+v", fresh)
		}
	}
}
