package web

import (
	"cmp"
	"fmt"
	"html/template"
	"regexp"
	"slices"
	"strconv"
	"time"

	"kontor/internal/i18n"
)

// A block of the inbox lists what came last first. What belongs together stays
// together, where its newest is:
//
//	New  9:00      New
//	Box CD2 8:00   Box CD1   <- the box, in its own order
//	Old  7:00      Box CD2
//	Box CD1 6:00   Old

// discEnd is what names a folder a part of a box: "Fog CD2", "Fog (Disc 2)".
var discEnd = regexp.MustCompile(`(?i)(?:[ _-]*[(\[]|[ _-]+|\b)(?:cd|dis[ck])[ _-]*\d+[)\]]?$`)

// Since is when the last file of a row was written: it waits since then.
func (r inboxRow) Since() (latest time.Time) {
	if r.Music != nil {
		return r.Music.Changed
	}
	for _, f := range r.Book.Files {
		if f.Touched.After(latest) {
			latest = f.Touched
		}
	}
	return latest
}

// Said says whether the line of an album says something before its time.
func (r inboxRow) Said() bool {
	m := r.Music
	found := len(m.Found.Candidates) > 0 && !m.Bootleg
	return r.Path() || m.Shut() != "" || found || m.GivenUp || len(r.Also()) > 0
}

// kin names what a row belongs to: a box by its folder, a book by its series.
func (r inboxRow) kin() string {
	if r.Music != nil {
		return discEnd.ReplaceAllString(r.Music.Folder, "")
	}
	if series := r.Book.Wanted().Series; len(series) > 0 {
		return r.Book.Library + "\x00" + series[0].Name
	}
	return r.Book.Folder
}

// part is the place of a book in its series, 0 for any other row.
func (r inboxRow) part() float64 {
	if r.Book == nil || len(r.Book.Wanted().Series) == 0 {
		return 0
	}
	n, _ := strconv.ParseFloat(r.Book.Wanted().Series[0].Part, 64) // "" and "1-3" are 0
	return n
}

// newestFirst orders a block; rows of one kin keep their order, by part. Kin
// and part are read once a row: the sort compares them often.
func newestFirst(rows []inboxRow) {
	type placed struct {
		row  inboxRow
		kin  string
		part float64
	}
	list := make([]placed, len(rows))
	latest, first := map[string]time.Time{}, map[string]int{}
	for i, row := range rows {
		one := placed{row, row.kin(), row.part()}
		list[i] = one
		if _, seen := first[one.kin]; !seen {
			first[one.kin] = i
		}
		if since := row.Since(); since.After(latest[one.kin]) {
			latest[one.kin] = since
		}
	}
	slices.SortStableFunc(list, func(a, b placed) int {
		return cmp.Or(latest[b.kin].Compare(latest[a.kin]), cmp.Compare(first[a.kin], first[b.kin]), cmp.Compare(a.part, b.part))
	})
	for i, one := range list {
		rows[i] = one.row
	}
}

// sinceTag says since when a row waits; "" if that is not known. Its words
// change with the day, its attributes never (see stampOf).
//
//	seit heute 16:29, seit gestern 09:00, seit 3 Tagen
func sinceTag(lang i18n.Lang, now, t time.Time) template.HTML {
	if t.Unix() <= 0 {
		return ""
	}
	t = t.In(now.Location())
	var words string
	switch days := daysApart(t, now); {
	case days <= 0:
		words = i18n.T(lang, "inbox.since.today", t.Format("15:04"))
	case days == 1:
		words = i18n.T(lang, "inbox.since.yesterday", t.Format("15:04"))
	default:
		words = i18n.T(lang, "inbox.since.days", number(lang, days))
	}
	return template.HTML(fmt.Sprintf(`<time datetime="%s" title="%s">%s</time>`,
		t.Format(time.RFC3339), when(lang, t), template.HTMLEscapeString(words)))
}

// daysApart counts the calendar days from one time to a later one; a day of
// 23 or 25 hours is one.
func daysApart(from, to time.Time) int {
	day := func(t time.Time) time.Time { return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC) }
	return int(day(to).Sub(day(from)) / (24 * time.Hour))
}
