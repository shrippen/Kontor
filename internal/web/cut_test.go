package web

import (
	"net/url"
	"testing"
)

// Every list is cut alike: it leads back, and behind its end is the last page.
func TestCutList(t *testing.T) {
	for _, c := range []struct {
		rows          int
		query         string
		from, to      int
		back, further string
	}{
		{0, "seite=3", 1, 0, "", ""},
		{0, "ab=3", 1, 0, "", ""},
		{25, "", 1, 10, "", "?seite=1"},
		{25, "seite=1", 11, 20, "?seite=0", "?seite=2"},
		{20, "seite=2", 11, 20, "?seite=0", ""},
		{25, "seite=99999999999999999999", 21, 25, "?seite=1", ""},
		{25, "seite=-1", 1, 10, "", "?seite=1"},
		{25, "ab=10", 11, 20, "ab=0", "ab=20"},
		{25, "ab=3", 4, 13, "ab=0", "ab=13"},
		{20, "ab=20", 11, 20, "ab=0", ""},
		{25, "ab=99999999999999999999", 21, 25, "ab=10", ""},
		{25, "ab=-1", 1, 10, "", "ab=10"},
	} {
		params, err := url.ParseQuery(c.query)
		if err != nil {
			t.Fatal(err)
		}
		at := pageAddress(params, pageField, "")
		if params.Has(rowField) {
			at = rowAddress(params, "", "")
		}

		shown, part := cutList(make([]int, c.rows), 10, at)
		if part.From != c.from || part.To != c.to || len(shown) != c.to-c.from+1 || part.Back != c.back || part.More != c.further {
			t.Errorf("%d rows, %q: %+v", c.rows, c.query, part)
		}
	}
}
