package web

import (
	"maps"
	"net/url"
	"slices"
	"strconv"

	"kontor/internal/services/books"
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

// cutRows cuts out the page the field asks for, or else the one with the book asked for.
func cutRows[T any](params url.Values, field, anchor string, rows []T, isOf func(T, string) bool) ([]T, cut) {
	ask := maps.Clone(params)
	ask.Del(whyField) // told once
	ask.Del(bookField)
	if at := indexOf(params, field, rows, isOf); at > 0 {
		ask.Set(field, strconv.Itoa(at/upkeepRows))
	}
	page, back, more := turn(ask, field, pagesOf(len(rows)))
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

// indexOf finds the row of the book asked for, -1 if none is or a page is.
func indexOf[T any](params url.Values, field string, rows []T, isOf func(T, string) bool) int {
	folder := params.Get(bookField)
	if folder == "" || params.Has(field) {
		return -1
	}
	return slices.IndexFunc(rows, func(row T) bool { return isOf(row, folder) })
}

// cutLists leaves of what can be put right, and of what waits, what the page shows.
func (d *fixData) cutLists(params url.Values, texts []books.TextFix) {
	var shown []books.TextFix
	if len(texts) > 0 {
		shown, d.Picks = cutRows(params, pageField, listAnchor, texts, func(one books.TextFix, folder string) bool { return one.Folder == folder })
		d.Texts = textRows(shown)
	} else {
		d.Folders, d.Picks = cutRows(params, pageField, listAnchor, d.Folders, func(one books.FolderFix, folder string) bool { return one.Folder == folder })
	}
	d.waits, d.Waits = cutRows(params, waitField, waitAnchor, waitingOf(d.Late, d.Left), waiter.isOf)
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
