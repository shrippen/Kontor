package fetch_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/fetch"
)

const lossyFog = `{"ref":"album/2","title":"fog","artist":"ANN","tracks":2,"quality":"lossy"}`

// better searches for a lossless copy of an album the library has as MP3 and
// returns the hits.
func (r *rig) better() fetch.Results {
	r.t.Helper()
	check(r.t, repos.NewAlbums(r.db).Put([]model.Entry{{Album: model.Album{Folder: "Ann/Fog", Artist: "Ann", Title: "Fog", Codec: "mpeg", Tracks: 2}}}))
	check(r.t, r.s.Better("Ann", "Fog"))
	return r.until("hits", func(v fetch.View) bool { return !v.Search.Running }).Search
}

// A search for a better copy leaves lossy hits out; the one taken is ordered
// lossless and fetched although the library has the album (Z-12).
func TestBetter(t *testing.T) {
	r := newRig(t, "one")
	r.write("one", "releases", lossyFog+","+fog)
	r.start("", fetch.Fetching)

	found := r.better()
	if !found.Better || len(found.Hits) != 1 || found.Hits[0].Quality != model.QualityLossless {
		t.Fatalf("hits %+v", found)
	}
	check(t, r.s.Take(found.ID, 0))
	if got := r.ended(model.DownloadDone); got.Folder != "auto/ANN - fog" {
		t.Error(got.Folder)
	}
	asked, err := os.ReadFile(filepath.Join(r.plugin("one"), "data", "requests"))
	check(t, err)
	if !strings.Contains(string(asked), `"quality":"lossless"`) {
		t.Errorf("%s", asked)
	}
}

// Stopped while it loads, nothing reaches the inbox.
func TestBetterStopped(t *testing.T) {
	r := newRig(t, "one")
	r.write("one", "wait", "")
	r.start("", fetch.Fetching)
	found := r.better()
	check(t, r.s.Take(found.ID, 0))
	r.loading()
	check(t, r.s.Delete(r.view().Queue[0].ID))
	r.stop()
	if there(r.inbox()) {
		t.Error("something is in the inbox")
	}
}
