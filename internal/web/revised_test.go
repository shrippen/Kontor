package web_test

import (
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kontor/internal/db"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/library"
)

// The changed entries show side by side and can be hidden (Z-03).
func TestRevisedPage(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	albums := repos.NewAlbums(d)
	const more = 5
	for i := range 200 + more {
		folder := fmt.Sprintf("Ann/Fog %03d", i)
		if err := albums.Put([]model.Entry{{Album: model.Album{Folder: folder, Artist: "Ann", Title: fmt.Sprintf("Fog %03d", i), ReleaseID: groupID(1)}}}); err != nil {
			t.Fatal(err)
		}
		changes := []model.Revision{{Tag: "ARTIST", Tracks: []string{"1-1", "1-2"}, Is: "<Joe>", Now: "久石譲"}, {Tag: model.TagReleaseID, Is: "x"}}
		if err := albums.SetRevised(folder, groupID(1), changes, time.Now(), time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	shows, form := visit(t, serve(t, d, library.New(albums, repos.NewMark(d), nil, rules(t))))

	shows("/wartung", `href="/wartung/eintraege"`)
	shows("/wartung/eintraege", "205 von 205", "Fog 000", "&lt;Joe&gt;", "久石譲", "1-1, 1-2", "gibt es dort nicht mehr", "release/"+groupID(1))
	form("/wartung/eintraege/ausblenden", url.Values{"folder": {"Ann/Fog 000"}}, http.StatusSeeOther)
	if all, err := albums.Revised(); err != nil || len(all) != 200+more-1 || strings.HasSuffix(all[0].Folder, "000") {
		t.Errorf("%d, %v", len(all), err)
	}
}
