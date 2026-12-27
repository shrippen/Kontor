package web_test

import (
	"context"
	"io"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// An album right in the music folder has the folder ".", which no address can
// hold: a browser makes "/album/." into "/album/".
func TestTopFolderAlbum(t *testing.T) {
	d := testkit.Database(t)
	folders := testkit.Folders(t)
	testkit.Audio(t, filepath.Join(folders[model.RootLibrary], "01.flac"), model.Tags{"ALBUM": {"Loose"},
		"ALBUMARTIST": {"Ann"}, "TITLE": {"Harbour"}, "LYRICS": {"[00:12.00]Fog"}})
	service := library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t))
	if _, err := service.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	server := serve(t, d, service)

	// The links of the pages of the album are followed, as a browser would.
	links := regexp.MustCompile(`(?:href|src)="(/(?:album|albumcover|cover|tags|liedtext|abgleich)[^"]*)"`)
	seen, open := map[string]bool{}, []string{"/bibliothek"}
	for len(open) > 0 {
		page := open[0]
		open = open[1:]
		status, body := get(t, server, page, "de")
		if status != http.StatusOK {
			t.Errorf("%s: %d", page, status)
			continue
		}
		for _, link := range links.FindAllStringSubmatch(body, -1) {
			to := strings.ReplaceAll(link[1], "&amp;", "&")
			if dotted := strings.Contains(to+"?", "/.?"); dotted {
				t.Errorf("%s links to %s", page, to)
				continue
			}
			if !seen[to] {
				seen[to], open = true, append(open, to)
			}
		}
	}
	for _, want := range []string{"/album/", "/tags/", "/albumcover/", "/liedtexte/"} {
		if !seen[want] {
			t.Errorf("no link to %s, but %v", want, seen)
		}
	}

	res, err := http.NewRequest(http.MethodGet, server.URL+"/api/v1/albums/", nil)
	if err != nil {
		t.Fatal(err)
	}
	res.Header.Set("Authorization", "Bearer "+tokenOf(t, server))
	got, err := http.DefaultClient.Do(res)
	if err != nil {
		t.Fatal(err)
	}
	defer got.Body.Close()
	if body, _ := io.ReadAll(got.Body); got.StatusCode != http.StatusOK || !strings.Contains(string(body), "Loose") {
		t.Errorf("api: %d %s", got.StatusCode, body)
	}
}
