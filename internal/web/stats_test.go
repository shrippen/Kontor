package web_test

import (
	"net/http"
	"strings"
	"testing"
)

func TestStatsPage(t *testing.T) {
	server := site(t)
	code, body := get(t, server, "/auswertung", "de")
	if code != http.StatusOK {
		t.Fatalf("/auswertung: %d", code)
	}
	for _, want := range []string{"<b>2</b><span>Alben</span>", "<b>0 min</b>", "Alben je Format", ">FLAC</span>",
		`href="/bibliothek?jahrzehnt=1990">1990</a>`, `href="/bibliothek?jahrzehnt=-1">ohne Jahr</a>`,
		"Kein Album nennt ein Genre.", `data-tip="FLAC · 1 Alben (50 %)"`, "Zuwachs je Monat", `class="chart-axis"`, "Zustand der Sammlung",
		"/static/kante/shrippen.js", "data-own-lang"} {
		if !strings.Contains(body, want) {
			t.Errorf("no %q", want)
		}
	}

	if _, body := get(t, server, "/bibliothek", "en"); !strings.Contains(body, `href="/auswertung">Statistics</a>`) {
		t.Error("the library does not link to the statistics")
	}
	if code, _ := get(t, server, "/static/kante/shrippen.js", ""); code != http.StatusOK {
		t.Errorf("shrippen.js: %d", code)
	}
}
