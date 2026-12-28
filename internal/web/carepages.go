package web

import (
	"maps"
	"net/url"
	"slices"
	"strconv"

	"kontor/internal/model"
	"kontor/internal/services/bookcare"
)

// The page of a finding has up to two long lists, each cut to pages of its own:
//
//	?art=book.folder&seite=2     the books to pick from
//	                &wartet=1    the books that wait
//	                &buch=Ann/x  the page with this book, of either
const (
	waitField = "wartet"
	bookField = "buch"

	listAnchor = "#liste"
	waitAnchor = "#wartet"
)

// cut is the part of a list that a page shows.
type cut struct {
	Page       int // from 0
	From, To   int // the rows, from 1
	Count      int // of all rows
	Back, More string
}

// Parts is how many pages the list has.
func (c cut) Parts() int { return pagesOf(c.Count) }

// Number is that of the page, from 1.
func (c cut) Number() int { return c.Page + 1 }

func pagesOf(rows int) int { return (rows + upkeepRows - 1) / upkeepRows }

// cutRows cuts out the page the field asks for.
func cutRows[T any](params url.Values, field, anchor string, rows []T) ([]T, cut) {
	page, back, more := turn(params, field, pagesOf(len(rows)))
	from, to := page*upkeepRows, min((page+1)*upkeepRows, len(rows))
	out := cut{Page: page, From: from + 1, To: to, Count: len(rows)}
	if back != "" {
		out.Back = back + anchor
	}
	if more != "" {
		out.More = more + anchor
	}
	return rows[from:to], out
}

// findBook has params ask for the page of a list with this book, unless they ask for one
// already, and says whether the list has it.
func findBook[T any](params url.Values, field, folder string, rows []T, isOf func(T, string) bool) bool {
	at := slices.IndexFunc(rows, func(row T) bool { return isOf(row, folder) })
	if at >= upkeepRows && !params.Has(field) {
		params.Set(field, strconv.Itoa(at/upkeepRows))
	}
	return at >= 0
}

// cutLists leaves of what can be put right, and of what waits, what the page shows.
func (d *fixData) cutLists(asked url.Values, texts []bookcare.TextFix) {
	params, waiting := maps.Clone(asked), waitingOf(d.Late, d.Left)
	params.Del(whyField)                                           // told once
	if folder := params.Get(bookField); folder != "" && !d.Looks { // the look may put it elsewhere
		params.Del(bookField)
		picks := findBook(params, pageField, folder, texts, func(one bookcare.TextFix, folder string) bool { return one.Folder == folder }) ||
			findBook(params, pageField, folder, d.Folders, func(one bookcare.FolderFix, folder string) bool { return one.Folder == folder })
		if findBook(params, waitField, folder, waiting, waiter.isOf) && !picks {
			d.SendTo = "?" + params.Encode() + waitAnchor
		}
	}

	if len(texts) > 0 {
		var shown []bookcare.TextFix
		shown, d.Picks = cutRows(params, pageField, listAnchor, texts)
		d.Texts = textRows(shown)
	} else {
		d.Folders, d.Picks = cutRows(params, pageField, listAnchor, d.Folders)
	}
	d.waits, d.Waits = cutRows(params, waitField, waitAnchor, waiting)
}

// afterLook is the query of the list once Kontor has looked around the books: of the same
// finding, book and pages.
func afterLook(kind model.HintKind, asked url.Values) string {
	params := url.Values{"art": {string(kind)}}
	for _, field := range []string{bookField, pageField, waitField} {
		if asked.Has(field) {
			params.Set(field, asked.Get(field))
		}
	}
	return "?" + params.Encode()
}

// pageAsked is the page of the list a form was sent from, for the way back; 0 for the first.
func pageAsked(params url.Values) int {
	page, err := strconv.Atoi(params.Get(pageField))
	if err != nil {
		return 0
	}
	return max(page, 0)
}

// onPage is the page as a part of an address after sep, "" for the first.
func onPage(sep string, page int) string {
	if page == 0 {
		return ""
	}
	return sep + pageField + "=" + strconv.Itoa(page)
}
