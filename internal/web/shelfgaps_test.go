package web_test

import (
	"strings"
	"testing"
)

// The tile "to tidy up" says that all is in order only where the maintenance may.
func TestShelfGaps(t *testing.T) {
	const fine, unread = "Alles in Ordnung.", "Noch nicht alles eingelesen."
	for _, one := range gapCases() {
		if one.says == "" || one.listed {
			continue
		}
		t.Run(one.name, func(t *testing.T) {
			s, server := newSides(t)
			one.do(s)
			_, body := get(t, server, "/", "de")
			if strings.Contains(body, fine) {
				t.Error("all in order, says the tile")
			}
			// A book alone is on the shelf, so the tiles show.
			if one.name == "books damaged" && !strings.Contains(body, unread) {
				t.Errorf("no %q in\n%s", unread, body)
			}
		})
	}
}
