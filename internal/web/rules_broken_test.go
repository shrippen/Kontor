package web_test

import (
	"net/http"
	"regexp"
	"strings"
	"testing"
)

// While kontor.yaml cannot be read at all, saving rules that work blames the
// file, not what was typed, and keeps that; wrong rules keep their own error.
func TestRulesFileUnreadable(t *testing.T) {
	const (
		broken = folderLines + "sure: [\n"
		file   = "geht kontor.yaml nicht"
		rules  = "So gehen die Regeln nicht"
	)
	for _, c := range []struct{ page, right, typed, wrong string }{
		{"/einstellungen/pfade", "paths:\n  rules:\n    - path: $albumartist/Typed/$title\n", "$albumartist/Typed/$title", "rules: ["},
		{"/einstellungen/tagregeln", "tags:\n  remove: [TYPED]\n", "remove: [TYPED]", "tags: ["},
		{"/einstellungen/kuenstlernamen", "artist_language:\n  countries: {CZ: original}\n", "countries: {CZ: original}", "defualt: en"},
	} {
		b := newSetupBench(t, folderLines)
		stamp := b.stamp(c.page, regexp.MustCompile(`name="stand" value="([0-9a-f]+)"`))
		b.write(broken)

		// Trying does not need the file.
		if body := b.send(c.page, http.StatusOK, "regeln", c.right, "stand", stamp); strings.Contains(body, rules) || strings.Contains(body, file) {
			t.Error(c.page, "trying complains")
		}
		body := b.send(c.page+"-speichern", http.StatusConflict, "regeln", c.right, "probiert", c.right, "stand", stamp)
		if !strings.Contains(body, file) || strings.Contains(body, rules) || !strings.Contains(body, c.typed) {
			t.Error(c.page, "saving:", body[strings.Index(body, "<main"):])
		}
		body = b.send(c.page+"-speichern", http.StatusOK, "regeln", c.wrong, "probiert", c.wrong, "stand", stamp)
		if !strings.Contains(body, rules) || strings.Contains(body, file) {
			t.Error(c.page, "wrong rules:", body[strings.Index(body, "<main"):])
		}
	}
}
