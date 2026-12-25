package web_test

import (
	"context"
	"net/http"
	"net/url"
	"path/filepath"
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

// A bootleg that is in the library says so in its row and at its preview,
// with both sounds to compare, and can still be stored (#192).
func TestInboxBootlegTwice(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	folders := testkit.Folders(t)
	server, in := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)
	testkit.Audio(t, filepath.Join(folders[model.RootInbox], "bootleg/Live/01.flac"), model.Tags{model.TagAlbum: {"Fog"}, model.TagAlbumArtist: {"Ann"}, model.TagTitle: {"One"}})
	if err := repos.NewAlbums(d).Put([]model.Entry{{Album: model.Album{Folder: "Ann/Fog", Artist: "Ann", Title: "Fog", Tracks: 1}}}); err != nil {
		t.Fatal(err)
	}
	watching(t, in)
	if err := in.Pass(context.Background(), time.Now().Add(2*neverQuiet), inbox.AlsoImport); err != nil {
		t.Fatal(err)
	}
	// The pass above ran ahead of time; a preview must not look older than it.
	if _, err := d.Exec("UPDATE matches SET searched = ?", time.Now().Add(-time.Minute).UnixNano()); err != nil {
		t.Fatal(err)
	}
	if _, err := in.Preview(context.Background(), "bootleg/Live", "", model.OriginOwner); err != nil {
		t.Fatal(err)
	}

	// The next pass looks whether the library can be written, see recheck.
	if err := in.Pass(context.Background(), time.Now().Add(2*neverQuiet), inbox.AlsoImport); err != nil {
		t.Fatal(err)
	}

	_, page := get(t, server, "/eingang", "de")
	for _, want := range []string{`data-state="warn">doppelt</span>`, "Schon in der Bibliothek: Ann/Fog", "Einlagern legt das Album ein zweites Mal an.", `class="table"`, `action="/eingang/einlagern"`} {
		if !strings.Contains(page, want) {
			t.Errorf("want %q on the page:\n%s", want, page)
		}
	}
	// A form of one's own is refused too.
	for _, field := range []string{"replace", "join"} {
		if code, _ := postBody(t, server, "/eingang/vorschau", url.Values{"folder": {"bootleg/Live"}, field: {"Ann/Fog"}}); code != http.StatusConflict {
			t.Errorf("%s of a bootleg: %d, want 409", field, code)
		}
	}
	for _, not := range []string{`name="replace"`, `name="join"`} {
		if strings.Contains(page, not) {
			t.Errorf("%s offered for a bootleg", not)
		}
	}
}
