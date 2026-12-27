package web_test

import (
	"net/url"
	"strings"
	"testing"

	"kontor/internal/repos"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// The inbox says that nothing is taken in after a copy was put back, until the
// button is pressed.
func TestInboxResting(t *testing.T) {
	d := testkit.Database(t)
	folders := testkit.Folders(t)
	server, _ := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)
	const button = `action="/eingang/freigeben"`
	if _, page := get(t, server, "/eingang", "de"); strings.Contains(page, button) {
		t.Error("told without a cause")
	}
	if _, err := d.Exec("INSERT INTO meta (name, value) VALUES ('resting', '1')"); err != nil {
		t.Fatal(err)
	}
	if _, page := get(t, server, "/eingang", "de"); !strings.Contains(page, button) {
		t.Error("not told")
	}
	post(t, server, "/eingang/freigeben", url.Values{}, "same-origin")
	if _, page := get(t, server, "/eingang", "de"); strings.Contains(page, button) {
		t.Error("still told")
	}
}
