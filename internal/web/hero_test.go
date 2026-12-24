package web_test

import (
	"regexp"
	"strings"
	"testing"
)

// The head of an album or book is dark in both themes. A role that Kante sets
// at :root as var(--x) keeps the page's colour there unless the head sets it
// again: the artist's link was dark green on dark in the light theme.
func TestHeadColours(t *testing.T) {
	_, css := get(t, site(t), "/static/kante/shrippen.css", "")

	// Every rule for the head, alone or last in a list: ".stage,.hero-album{"
	head := strings.Join(regexp.MustCompile(`(?m)^[^{}\n]*\.hero-album\{[^}]*\}`).FindAllString(css, -1), "")
	for _, role := range []string{"--link:", "--danger-text:"} {
		if !strings.Contains(head, role) {
			t.Errorf(".hero-album does not set %s", role)
		}
	}
}
