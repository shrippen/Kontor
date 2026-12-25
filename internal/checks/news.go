package checks

import (
	"cmp"
	"slices"
	"strings"

	"kontor/internal/model"
	"kontor/internal/wrkit"
)

// kindOrder is the order of the sections of a discography; other kinds
// follow by name.
var kindOrder = []string{model.KindAlbum, model.KindEP, model.KindSingle}

// Known is what decides whether a release is new.
type Known struct {
	Owned  map[string]string // album folder by release group
	Hidden map[string]bool   // release groups the owner hid
	Today  string            // e.g. 2026-12-23

	Got map[string]model.DownloadState // of the download by release group
}

// Lend names each date as closely as a watched one knows it, for the pages
// alone: a list without a date takes another's, "2026" takes "2026-12-03". A
// date is never replaced by one that says otherwise, so an old work a label
// brings out anew stays 1999 on the artist's page and is new on the label's;
// so may the page of one no longer watched name another day than the news.
// Telling and fetching go by each list's own dates. dates are by release group.
func Lend(groups []model.ReleaseGroup, dates map[string][]string) {
	for i := range groups {
		groups[i].FirstDate = closest(groups[i].FirstDate, dates[groups[i].ID])
	}
}

// closest is the soonest of the dates that say date more closely, else date.
func closest(date string, known []string) string {
	out := date
	for _, other := range known {
		if strings.HasPrefix(other, date) && wrkit.Sooner(other, out) {
			out = other
		}
	}
	return out
}

// ShownNews is News as the pages tell it: what is new for any watched one. A
// list without a date takes another's, vague dates are named as closely as
// Lend does, and what may not be out yet is announced (Hold).
func ShownNews(watched []model.Watched, groups map[string][]model.ReleaseGroup, known Known, dates map[string][]string) (fresh, announced []model.News) {
	for _, list := range groups {
		for i := range list {
			// Only here: a vague date decides by itself what is new.
			if list[i].FirstDate == "" {
				Lend(list[i:i+1], dates)
			}
		}
	}
	fresh, announced = News(watched, groups, known)
	for _, news := range [][]model.News{fresh, announced} {
		for i := range news {
			news[i].Group.FirstDate = closest(news[i].Group.FirstDate, dates[news[i].Group.ID])
		}
	}
	slices.SortFunc(fresh, func(a, b model.News) int { return byDate(b, a) })
	return Hold(fresh, announced, known.Today)
}

// News picks what is new for the watched artists (B-03): a release group of
// a kind they are watched for, dated from their day on, not in the library
// and not hidden. One of several artists comes once. What is dated after
// today is announced. Fresh is newest first, announced soonest first.
func News(watched []model.Watched, groups map[string][]model.ReleaseGroup, known Known) (fresh, announced []model.News) {
	found := map[string]*model.News{}
	for _, artist := range watched {
		for _, g := range groups[artist.ID] {
			if _, owned := known.Owned[g.ID]; owned || known.Hidden[g.ID] {
				continue
			}
			if !wantedKind(g, artist.Kinds) || !dated(g.FirstDate, artist.Since) {
				continue
			}
			if found[g.ID] == nil {
				found[g.ID] = &model.News{Group: g, By: artist, Got: known.Got[g.ID]}
			}
			// A label dates it by its own release, which may come later.
			if first := &found[g.ID].Group.FirstDate; wrkit.Sooner(g.FirstDate, *first) {
				*first = g.FirstDate
			}
			// The first artist it is fetched for counts, before that one
			// whose day is sure.
			sure := out(g.FirstDate, artist.Since, known.Today)
			if n := found[g.ID]; n.By.ID == artist.ID || fetchRank(artist, sure) > fetchRank(n.By, n.Out) {
				n.By, n.Out = artist, sure
			}
			add(found[g.ID], artist, g.Artist)
		}
	}

	for _, news := range found {
		if len(news.Artists) == 0 && news.Group.Artist != "" {
			news.Artists = []string{news.Group.Artist}
		}
		if after(news.Group.FirstDate, known.Today) {
			announced = append(announced, *news)
			continue
		}
		fresh = append(fresh, *news)
	}
	slices.SortFunc(announced, byDate)
	slices.SortFunc(fresh, func(a, b model.News) int { return byDate(b, a) })
	return fresh, announced
}

// byDate orders releases by date, then by name.
func byDate(a, b model.News) int {
	return cmp.Or(strings.Compare(a.Group.FirstDate, b.Group.FirstDate), strings.Compare(a.Group.Title, b.Group.Title), strings.Compare(a.Group.ID, b.Group.ID))
}

// Hold moves what may not be out yet from fresh to announced, soonest first:
// on 2026-12-23 a release of "2026" or "2026-12" waits there.
func Hold(fresh, announced []model.News, today string) (out, soon []model.News) {
	soon = slices.Clone(announced)
	for _, news := range fresh {
		if pending(news.Group.FirstDate, today) {
			soon = append(soon, news)
			continue
		}
		out = append(out, news)
	}
	slices.SortFunc(soon, byDate)
	return out, soon
}

// Begun counts the announced that may be out by now: of "2026" or "2026-12"
// that year or month runs.
func Begun(announced []model.News, today string) int {
	n := 0
	for _, news := range announced {
		if begun(news.Group.FirstDate, today) {
			n++
		}
	}
	return n
}

// Undated finds what News leaves out only for want of a date: of groups,
// which have none and could be new else, those of a wanted kind.
func Undated(watched []model.Watched, groups map[string][]model.ReleaseGroup) model.Undated {
	out := model.Undated{Groups: map[string]bool{}}
	for _, artist := range watched {
		has := false
		for _, g := range groups[artist.ID] {
			if !wantedKind(g, artist.Kinds) {
				continue
			}
			has, out.Groups[g.ID] = true, true
		}
		if has {
			out.By = append(out.By, artist)
		}
	}
	return out
}

// add notes who it is new for: an artist by name, a label or series beside
// the artist of the release.
func add(news *model.News, watched model.Watched, by string) {
	if watched.Kind != model.WatchLabel && watched.Kind != model.WatchSeries {
		news.Artists = append(news.Artists, watched.Name)
		return
	}
	news.Through = append(news.Through, watched.Name)
	if news.Group.Artist == "" {
		news.Group.Artist = by
	}
}

// fetchRank orders the artists of one release by how far it may be fetched
// for them: not at all, once its day is sure, now. Of equals an artist goes
// before a label or series, which knows the name only as credited.
func fetchRank(artist model.Watched, sure bool) int {
	const (
		byArtist = 1 << iota
		fetches
		now
	)
	rank := 0
	if artist.Kind == model.WatchArtist {
		rank += byArtist
	}
	if artist.Mode == model.WatchFetch {
		rank += fetches
	}
	if artist.Mode == model.WatchFetch && sure {
		rank += now
	}
	return rank
}

// wantedKind says whether every kind of a release group is wanted: a live
// album needs both Album and Live.
func wantedKind(g model.ReleaseGroup, kinds []string) bool {
	if !slices.Contains(kinds, g.Type) {
		return false
	}
	return !slices.ContainsFunc(g.Secondary, func(kind string) bool { return !slices.Contains(kinds, kind) })
}

// dated says whether a date lies on or after since. A date without month or
// day counts when its year or month is that of since or later: better told
// than missed. No date is never new.
func dated(date, since string) bool {
	return date != "" && date >= since[:min(len(date), len(since))]
}

// out says whether a release came out for sure from since to today: of a
// bare month or year both ends must lie in between.
func out(date, since, today string) bool {
	first := (date + "-01-01")[:len(model.DateFormat)]
	if len(date) == len(model.DateFormat) {
		return first >= since && date <= today
	}
	return first >= since && date < today[:len(date)]
}

// after says whether a date lies in the future. 2026 is not after any day of
// 2026.
func after(date, today string) bool {
	return date > today[:min(len(date), len(today))]
}

// pending says whether a release may not be out yet: dated after today, or
// with a month or year that runs.
func pending(date, today string) bool {
	return after(date, today) || begun(date, today)
}

// begun says whether a month or year without a day runs today.
func begun(date, today string) bool {
	return date != "" && len(date) < len(today) && strings.HasPrefix(today, date)
}

// Discography sorts the release groups of an artist into sections by kind,
// each newest first, and counts those the library holds (L-06).
func Discography(groups []model.ReleaseGroup, known Known) (sections []model.Section, have int) {
	byKind := map[string][]model.Work{}
	for _, g := range groups {
		kind := strings.TrimPrefix(strings.Join(append([]string{g.Type}, g.Secondary...), " · "), " · ")
		folder, ok := known.Owned[g.ID]
		if ok {
			have++
		}
		byKind[kind] = append(byKind[kind], model.Work{Group: g, Folder: folder, Got: known.Got[g.ID], Coming: known.Today != "" && pending(g.FirstDate, known.Today)})
	}

	for kind, works := range byKind {
		slices.SortFunc(works, func(a, b model.Work) int {
			return cmp.Or(strings.Compare(b.Group.FirstDate, a.Group.FirstDate), strings.Compare(a.Group.Title, b.Group.Title))
		})
		sections = append(sections, model.Section{Kind: kind, Works: works})
	}
	slices.SortFunc(sections, func(a, b model.Section) int {
		return cmp.Or(cmp.Compare(kindRank(a.Kind), kindRank(b.Kind)), strings.Compare(a.Kind, b.Kind))
	})
	return sections, have
}

func kindRank(kind string) int {
	if i := slices.Index(kindOrder, kind); i >= 0 {
		return i
	}
	return len(kindOrder)
}
