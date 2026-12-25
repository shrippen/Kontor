package web_test

import (
	"context"
	"html"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"kontor/internal/db"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/inbox"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// A row of the music shows its cover, as a small JPEG of its own address;
// without one the placeholder stays (#184).
func TestInboxMusicCover(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	folders := testkit.Folders(t)
	server, in := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)

	for _, folder := range []string{"bootleg/With ü", "bootleg/Without"} {
		testkit.Audio(t, filepath.Join(folders[model.RootInbox], folder, "01.flac"), model.Tags{model.TagAlbum: {"Fog"}})
	}
	if err := os.WriteFile(filepath.Join(folders[model.RootInbox], "bootleg/With ü/cover.jpg"), testkit.Cover(t), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := in.Pass(context.Background(), time.Now().Add(2*neverQuiet), inbox.OnlySearch); err != nil {
		t.Fatal(err)
	}

	_, page := get(t, server, "/eingang", "de")
	address := regexp.MustCompile(`<img src="(/eingang/cover\?[^"]*)" alt=""`).FindAllStringSubmatch(page, -1)
	if len(address) != 1 || !strings.Contains(html.UnescapeString(address[0][1]), "bootleg%2FWith+%C3%BC") {
		t.Fatalf("want one picture, of bootleg/With: %v\n%s", address, page)
	}

	code, picture := get(t, server, html.UnescapeString(address[0][1]), "de")
	if code != http.StatusOK || !strings.HasPrefix(picture, "\xff\xd8") {
		t.Errorf("the picture: %d, %d bytes, want a JPEG", code, len(picture))
	}
	if code, _ := get(t, server, "/eingang/cover?folder=bootleg%2FWithout", "de"); code != http.StatusNotFound {
		t.Errorf("no picture: %d", code)
	}
}
