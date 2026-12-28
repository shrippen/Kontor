package web

import (
	"html/template"
	"strings"
	"testing"

	"kontor/internal/i18n"
)

// The parts written for the stamp are the parts of the page: it is not
// rendered a second time.
func TestInboxRenderedOnce(t *testing.T) {
	data := inboxView{Head: "<i>head</i>", Body: "<i>list</i>", How: "<i>how</i>"}
	var page strings.Builder
	if err := parse()["eingang"].Execute(&page, view{Page: "eingang", Lang: i18n.Lang("de"), Data: data}); err != nil {
		t.Fatal(err)
	}
	for _, part := range []template.HTML{data.Head, data.Body, data.How} {
		if !strings.Contains(page.String(), string(part)) {
			t.Errorf("%s was rendered again", part)
		}
	}
}
