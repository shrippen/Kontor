package web

import (
	"strings"
	"testing"

	"kontor/internal/i18n"
	"kontor/internal/services/inbox"
)

// A next try whose time is past has none to show: the row says soon.
func TestInboxReimportSoon(t *testing.T) {
	for lang, want := range map[i18n.Lang]string{
		i18n.German:     "Einlagern ging gerade nicht; Kontor versucht es gleich wieder.",
		i18n.Lang("en"): "Storing did not work just now; Kontor tries again shortly.",
	} {
		var out strings.Builder
		row := inbox.Result{Reimport: &inbox.Reimport{Soon: true}}
		if err := parse()["eingang"].ExecuteTemplate(&out, "album-wait", []any{lang, row}); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), want) {
			t.Errorf("%q missing: %q", want, out.String())
		}
	}
}
