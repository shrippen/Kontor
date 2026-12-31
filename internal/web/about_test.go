package web_test

import (
	"strings"
	"testing"

	"kontor/internal/repos"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
	"kontor/internal/web"
)

// Every page names the version and leads to the page about Kontor; nobody
// signed out reads it.
func TestVersionShown(t *testing.T) {
	d, folders := testkit.Database(t), testkit.Folders(t)
	lib := library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t))
	server, _ := serveInbox(t, d, lib, folders, nil)

	for _, path := range []string{"/", "/eingang", "/wartung"} {
		holds(t, server, path, `<a href="/ueber">Kontor 1.2.3</a>`)
	}
	holds(t, server, "/ueber", "Über Kontor", "1.2.3", `href="https://shrippen.github.io/Kontor/#v1.2.3"`,
		`href="https://github.com/shrippen/Kontor"`, "GPL-3.0", `href="/gesundheit/diagnose"`)

	delete(tokens, server)
	if _, body := get(t, server, "/anmelden", "de"); body == "" || strings.Contains(body, "1.2.3") {
		t.Error("the sign-in names the version")
	}
}

// A build between two releases has no entry of its own in the changelog.
func TestNewsOf(t *testing.T) {
	const site = "https://shrippen.github.io/Kontor/"
	for version, want := range map[string]string{"0.1.2": site + "#v0.1.2", "0.1.2-3-g69d65320": site + "#changes", "dev": site + "#changes"} {
		if got := web.NewsOf(version); got != want {
			t.Errorf("%s: %s", version, got)
		}
	}
}
