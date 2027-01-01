package web_test

import (
	"net/http"
	"regexp"
	"strings"
	"testing"
)

// While kontor.yaml cannot be read at all, staging rules that work blames the
// file, not what was typed, and keeps that; wrong rules keep their own error.
func TestRulesFileUnreadable(t *testing.T) {
	const (
		broken = folderLines + "sure: [\n"
		why    = "did not find expected node content"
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
		if !strings.Contains(body, file) || !strings.Contains(body, why) || strings.Contains(body, rules) || !strings.Contains(body, c.typed) {
			t.Error(c.page, "staging:", body[strings.Index(body, "<main"):])
		}
		body = b.send(c.page+"-speichern", http.StatusOK, "regeln", c.wrong, "probiert", c.wrong, "stand", stamp)
		if !strings.Contains(body, rules) || strings.Contains(body, file) {
			t.Error(c.page, "wrong rules:", body[strings.Index(body, "<main"):])
		}
	}
}

// A file that can be read and does not work says what is wrong with it. It is
// not to blame for a text that no file would take.
func TestRulesFileInvalid(t *testing.T) {
	const page, right = "/einstellungen/pfade", "paths:\n  rules:\n    - path: $albumartist/Typed/$title\n"
	b := newSetupBench(t, folderLines)
	stamp := b.stamp(page, regexp.MustCompile(`name="stand" value="([0-9a-f]+)"`))
	for file, why := range map[string]string{"sure: 12\n": "von 80 bis 100", "nosuchkey: 1\n": "field nosuchkey not found"} {
		b.write(folderLines + file)
		body := b.send(page+"-speichern", http.StatusConflict, "regeln", right, "probiert", right, "stand", stamp)
		if !strings.Contains(body, "geht kontor.yaml nicht") || !strings.Contains(body, why) || strings.Contains(body, "Diesen Abschnitt kann Kontor nicht") {
			t.Errorf("%q: %s", file, body[strings.Index(body, "<main"):])
		}
	}

	b.write(folderLines + "sure: 12\n")
	quoted := strings.Replace(right, "paths:", `"paths":`, 1)
	body := b.send(page+"-speichern", http.StatusOK, "regeln", quoted, "probiert", quoted, "stand", stamp)
	if !strings.Contains(body, "So gehen die Regeln nicht") || strings.Contains(body, "geht kontor.yaml nicht") {
		t.Error("quoted:", body[strings.Index(body, "<main"):])
	}
}

// The rules of a library of audiobooks can only be staged while kontor.yaml
// works: the page says so and keeps what was typed.
func TestRulesBooksFileBroken(t *testing.T) {
	const (
		page  = "/einstellungen/buchregeln"
		typed = "$author/Typed - $title"
		right = "paths:\n  rules:\n    - path: " + typed + "\n"
	)
	b := newSetupBench(t, folderLines+shelfLines)
	stamp := b.stamp(page+"?nummer=0", regexp.MustCompile(`name="stand" value="([0-9a-f]+)"`))
	for file, why := range map[string]string{
		"sure: [\n":      "did not find expected node content",
		"sure: 12\n":     "von 80 bis 100",
		"nosuchkey: 1\n": "field nosuchkey not found",
	} {
		b.write(folderLines + shelfLines + file)
		body := b.send(page, http.StatusConflict, "nummer", "0", "name", "Bücher", "stand", stamp, "regeln", right)
		for _, want := range []string{"geht kontor.yaml nicht", why, typed, `value="Bücher"`, `value="` + stamp + `"`, `<details class="fold" open>`} {
			if !strings.Contains(body, want) {
				t.Errorf("%q: no %q in %s", file, want, body[strings.Index(body, "<main"):])
			}
		}
	}

	// Nothing was staged.
	b.write(folderLines + shelfLines)
	if body := b.shows(page+"?nummer=0", "de", "$author/$title"); strings.Contains(body, typed) {
		t.Error("staged")
	}
}
