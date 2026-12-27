package web

import (
	"testing"

	"kontor/internal/i18n"
)

// A name typed whole stands before those that merely begin with it.
func TestQuickExactPage(t *testing.T) {
	upkeep := string(menuUpkeep)
	group := matching(i18n.German, "quick.pages", "wartung", []quickLink{{key: upkeep, link: "/a", library: "Plays"}, {key: upkeep, link: "/wartung"}})
	if group.Hits[0].Link != "/wartung" {
		t.Errorf("%v", group.Hits)
	}
}
