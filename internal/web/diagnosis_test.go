package web_test

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

// The page shows the whole report, and it can be saved as it is.
func TestDiagnosisPage(t *testing.T) {
	server := site(t)

	code, body := get(t, server, "/gesundheit/diagnose", "de")
	for _, want := range []string{"Diagnosebericht", "settings:", "migrations:", `href="/gesundheit/diagnose.yaml"`, `class="copy-btn"`} {
		if code != http.StatusOK || !strings.Contains(body, want) {
			t.Errorf("%d, no %q", code, want)
		}
	}
	if _, body := get(t, server, "/gesundheit", "en"); !strings.Contains(body, `href="/gesundheit/diagnose">Diagnosis report`) {
		t.Error("the page on health does not lead there")
	}

	resp, err := server.Client().Get(server.URL + "/gesundheit/diagnose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	text, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	// Without the cookie of the owner it is the sign-in, not the report.
	if strings.Contains(string(text), "migrations:") {
		t.Error("the report goes to anybody")
	}

	_, saved := get(t, server, "/gesundheit/diagnose.yaml", "en")
	if !strings.HasPrefix(saved, "# Kontor diagnosis report") || !strings.Contains(saved, "settings:") {
		t.Errorf("download:\n%s", saved)
	}
}
