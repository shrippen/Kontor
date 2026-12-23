package web_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Kante's btn-primary has the colour of the page: it belongs into a yellow
// box, which Kontor has none of. On the page the main button is btn-accent.
func TestMainButtons(t *testing.T) {
	names, err := filepath.Glob("templates/*.html")
	if err != nil || len(names) == 0 {
		t.Fatalf("%q, %v", names, err)
	}
	for _, name := range names {
		text, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(text), "btn-primary") {
			t.Errorf("%s: a button that cannot be seen", name)
		}
	}
}
