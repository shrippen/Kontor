package web_test

import (
	"os"
	"strings"
	"testing"
)

// Without JavaScript no run of the audiobooks renews its page: each has a link
// to load it again.
func TestBookRunsReload(t *testing.T) {
	for _, page := range []string{"buchwartung", "originale"} {
		source, err := os.ReadFile("templates/" + page + ".html")
		if err != nil {
			t.Fatal(err)
		}
		runs := strings.Split(string(source), `data-scan="`)[1:]
		for i, run := range runs {
			run, _, _ = strings.Cut(run, "<script")
			if !strings.Contains(run, "<noscript><a ") {
				t.Errorf("%s: run %d of %d has none", page, i+1, len(runs))
			}
		}
	}
}
