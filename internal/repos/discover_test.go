package repos_test

import (
	"slices"
	"testing"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/testkit"
)

// With an ID only kind and ID count: the page names an album "artist – title",
// a script may name it otherwise. Without an ID the name is all there is.
func TestHiddenByID(t *testing.T) {
	d := testkit.Database(t)
	r := repos.NewDiscover(d)
	album := func(name string) model.Hidden {
		return model.Hidden{Kind: model.HiddenAlbum, ID: "g", Name: name}
	}
	sea, sky := model.Hidden{Kind: model.HiddenArtist, Name: "Sea"}, model.Hidden{Kind: model.HiddenArtist, Name: "Sky"}
	is := func(want ...model.Hidden) {
		t.Helper()
		if got, err := r.Hidden(); err != nil || !slices.Equal(got, want) {
			t.Errorf("%v %v, want %v", got, err, want)
		}
	}
	do := func(change func(model.Hidden) error, all ...model.Hidden) {
		t.Helper()
		for _, h := range all {
			if err := change(h); err != nil {
				t.Fatal(err)
			}
		}
	}

	do(r.Hide, album("Ann – Old Fog"), album("Old Fog"), sea, sky, sea)
	is(album("Ann – Old Fog"), sea, sky)
	do(r.Show, album("Old Fog"), sea)
	is(sky)

	// Rows stored twice before go together.
	if _, err := d.Exec("INSERT INTO discover_hidden (kind, id, name) VALUES ('album', 'g', 'one'), ('album', 'g', 'two')"); err != nil {
		t.Fatal(err)
	}
	do(r.Show, album("one"))
	is(sky)
}
