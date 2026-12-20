package web

import (
	"strings"
	"testing"

	"kontor/internal/i18n"
	"kontor/internal/services/library"
)

// While a scan runs every page shows how far it is; a failed scan says why.
func TestScanStrip(t *testing.T) {
	pages := parse()
	for _, c := range []struct {
		state library.Progress
		want  []string
	}{
		{library.Progress{Running: true, Read: 300, Total: 941}, []string{"data-scan", "300 von 941", "--p:31%", "/static/kontor.js", `data-failed="Einlesen gescheitert: %s"`, "data-lost="}},
		{library.Progress{Running: true}, []string{"is-indeterminate", "Sucht nach Neuem"}},
		{library.Progress{Err: "no music in the library; is it mounted?"}, []string{"callout", "is it mounted?"}},
	} {
		var out strings.Builder
		if err := pages["regal"].ExecuteTemplate(&out, "scan", view{Lang: i18n.Lang("de"), Scan: c.state}); err != nil {
			t.Fatal(err)
		}
		for _, want := range c.want {
			if !strings.Contains(out.String(), want) {
				t.Errorf("%+v: no %q in %s", c.state, want, out.String())
			}
		}
	}
}
