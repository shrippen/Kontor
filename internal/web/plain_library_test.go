package web

import (
	"fmt"
	"strings"
	"testing"

	"kontor/internal/i18n"
	"kontor/internal/plan"
)

// The colon of a title is no root: the file keeps its whole name.
func TestPlainColonName(t *testing.T) {
	err := fmt.Errorf("%w: two files for %q", plan.ErrPlan, "Ann/Fog/01 Re: Stacks.flac")
	if got := plainText(i18n.German, err.Error()).Said; !strings.Contains(got, "„01 Re: Stacks.flac“") {
		t.Errorf("got %q", got)
	}
}

// Of two libraries that lack a folder each sentence names its own, and what the
// music holds up is said to be the music.
func TestPlainUnready(t *testing.T) {
	lines := []struct{ line, want string }{
		{"Romane: music folder is not there", "„Romane“: Ein Musikordner fehlt."},
		{"Krimis: music folder is not there", "„Krimis“: Ein Musikordner fehlt."},
		{`Romane: no book is stored or taken back while the music is not there: this is not the library Kontor knows; is it mounted?`,
			"„Romane“: Es liegt an der Musik:"},
		// The command that helps stays in sight.
		{`Romane: no book is stored or taken back while the music is not there: the library is empty; if that is right, run "kontor adopt" once`,
			"kontor adopt"},
	}
	for _, c := range lines {
		if got := unreadySaid(i18n.German, []string{"Romane", "Krimis"}, c.line).Said; !strings.Contains(got, c.want) {
			t.Errorf("%q\n\t got %q\n\twant %q", c.line, got, c.want)
		}
	}
}
