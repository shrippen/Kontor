package web

import (
	"net/url"
	"strconv"
)

// Long lists are shown in pages:
//
//	?seite=1  pages counted from 0 (some lists name their field otherwise)
//	?ab=200   the rows from 200 on
//
// An address behind the end of a list, which got shorter, shows the last page.

// rowField in an address counts rows; every other field of a list counts pages.
const rowField = "ab"

// cut is the part of a list that a page shows.
type cut struct {
	Page       int // from 0
	From, To   int // the rows, from 1
	Count      int // of all rows
	Parts      int // how many pages the list has
	Back, More string
}

// Number is that of the page, from 1.
func (c cut) Number() int { return c.Page + 1 }

// address is how the pages of a list are named.
type address struct {
	asked url.Values
	field string
	link  func(value int) string
}

// pageAddress counts pages in a field and keeps the rest of the query: ?q=x&seite=1#liste.
func pageAddress(asked url.Values, field, anchor string) address {
	link := func(page int) string { return with(asked, field, strconv.Itoa(page)) + anchor }
	return address{asked: asked, field: field, link: link}
}

// rowAddress counts rows after a fixed start: /wartung?art=cover&ab=200#liste
// comes from "/wartung?art=cover&" and "#liste".
func rowAddress(asked url.Values, start, anchor string) address {
	link := func(row int) string { return start + rowField + "=" + strconv.Itoa(row) + anchor }
	return address{asked: asked, field: rowField, link: link}
}

// value is what the address asks for; nothing and nonsense are the start.
func (a address) value() int {
	n, _ := strconv.Atoi(a.asked.Get(a.field)) // too big a number is the biggest
	return max(n, 0)
}

// cutList cuts out of rows the page of size the address asks for.
func cutList[T any](rows []T, size int, at address) ([]T, cut) {
	out := window(len(rows), size, at)
	return rows[out.From-1 : out.To], out
}

// window is cutList for a list of which only the length is known, as a service
// cuts it.
func window(count, size int, at address) cut {
	out := cut{Count: count, Parts: pagesOf(count, size)}
	last := max(out.Parts-1, 0)
	if at.field != rowField {
		out.Page = min(at.value(), last) // a made-up big page would overflow
		out.Back, out.More = beside(out.Page, 0, last, at.link)
		out.From, out.To = out.Page*size+1, min((out.Page+1)*size, count)
		return out
	}

	start := at.value()
	if start >= count {
		start = last * size
	}
	out.Page, out.From, out.To = start/size, start+1, min(start+size, count)
	if start > 0 {
		out.Back = at.link(max(start-size, 0))
	}
	if out.To < count {
		out.More = at.link(out.To)
	}
	return out
}

func pagesOf(rows, size int) int { return (rows + size - 1) / size }

// beside links the pages before and after page, where first and last are not passed.
func beside(page, first, last int, link func(page int) string) (back, more string) {
	if page > first {
		back = link(page - 1)
	}
	if page < last {
		more = link(page + 1)
	}
	return back, more
}

// turn picks one of pages, for lists that are not cut here, and links those
// beside it.
func turn(params url.Values, field string, pages int) (page int, back, more string) {
	at := pageAddress(params, field, "")
	last := max(pages-1, 0)
	page = min(at.value(), last)
	back, more = beside(page, 0, last, at.link)
	return page, back, more
}
