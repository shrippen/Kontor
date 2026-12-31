package web_test

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/discover"
)

// read asks an address and wants it answered.
func read(t *testing.T, server *httptest.Server, path, secret string) map[string]any {
	t.Helper()
	res, got := call(t, server, http.MethodGet, path, secret, "")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("%s: %d %v", path, res.StatusCode, got)
	}
	return got
}

// suggested serves a library for which one search has found two artists and an
// album, and Deezer failed at asked.
func suggested(t *testing.T, asked time.Time) *httptest.Server {
	t.Helper()
	w, d := discoverWorld(t, annID, deezerOnly)
	store := repos.NewDiscover(d)
	if err := errors.Join(
		store.SetFound([]model.Similar{{Artist: model.Artist{ID: boID, Name: "Bo"}, Because: []string{"Ann"}},
			{Artist: model.Artist{Name: "Nameless"}, Because: []string{"Ann"}}}),
		repos.NewWatched(d).SetGroups(annID, []model.ReleaseGroup{{ID: groupID(2), Title: "Old Fog", Type: "Album", FirstDate: "1999"}},
			model.ListWhole, time.Now()),
		store.SetTried(model.ServiceDeezer, annID, repos.Tried{At: asked}),
		store.SetTrouble(model.ServiceDeezer, model.TroubleAnswer)); err != nil {
		t.Fatal(err)
	}
	return w
}

// The items of the two lists of suggested.
var (
	suggestedBo = map[string]any{"artist_id": boID, "name": "Bo", "because": []any{"Ann"},
		"url": "https://musicbrainz.org/artist/" + boID}
	suggestedNameless = map[string]any{"artist_id": "", "name": "Nameless", "because": []any{"Ann"}, "url": ""}
	suggestedFog      = map[string]any{"release_group_id": groupID(2), "title": "Old Fog", "date": "1999", "artist_id": annID,
		"artist": "Ann", "more_of_artist": 0.0, "download": "", "url": "https://musicbrainz.org/release-group/" + groupID(2)}
)

// lists are the items of an address, to be what is wanted.
func lists(t *testing.T, server *httptest.Server, path, secret string, want ...any) {
	t.Helper()
	if got := read(t, server, path, secret)["items"]; !reflect.DeepEqual(got, append([]any{}, want...)) {
		t.Errorf("%s: %v, want %v", path, got, want)
	}
}

// The API tells what the page shows.
func TestAPIDiscover(t *testing.T) {
	asked := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	w := suggested(t, asked)
	secret := tokenOf(t, w)

	state := read(t, w, "/api/v1/discover", secret)
	told, _ := state["asked"].(string)
	if at, err := time.Parse(time.RFC3339, told); err != nil || !at.Equal(asked) {
		t.Errorf("asked: %v", state)
	}
	if state["on"] != true || state["searching"] != false || state["ran"] != true {
		t.Errorf("state: %v", state)
	}
	if want := []any{map[string]any{"source": "deezer", "kind": "answer"}}; !reflect.DeepEqual(state["troubles"], want) {
		t.Errorf("troubles: %v", state["troubles"])
	}

	lists(t, w, "/api/v1/discover/artists", secret, suggestedBo, suggestedNameless)
	lists(t, w, "/api/v1/discover/albums", secret, suggestedFog)
	lists(t, w, "/api/v1/discover/artists?per_page=1&page=2", secret, suggestedNameless)
	holds(t, w, "/entdecken", "Bo", "Nameless", "Old Fog", "ähnlich wie Ann")
}

// What was put aside on the page is left out.
func TestAPIDiscoverHidden(t *testing.T) {
	w := suggested(t, time.Now())
	secret := tokenOf(t, w)
	for _, form := range []url.Values{{"art": {"artist"}, "id": {boID}, "name": {"Bo"}},
		{"art": {"album"}, "id": {groupID(2)}, "name": {"Old Fog"}}} {
		if status, _ := postLocation(t, w, "/entdecken/ausblenden", form); status != http.StatusSeeOther {
			t.Fatal(status)
		}
	}
	lists(t, w, "/api/v1/discover/artists", secret, suggestedNameless)
	lists(t, w, "/api/v1/discover/albums", secret)
}

// Before any search, and switched off, the answers are empty; reading starts
// no search.
func TestAPIDiscoverEmpty(t *testing.T) {
	for _, on := range []bool{true, false} {
		w, d := discoverWorld(t, annID, deezerOnly)
		if !on {
			w, d = discoverWorld(t, annID)
		}
		secret := tokenOf(t, w)

		state := read(t, w, "/api/v1/discover", secret)
		if _, told := state["asked"]; told || state["on"] != on || state["ran"] != false || state["searching"] != false ||
			!reflect.DeepEqual(state["troubles"], []any{}) {
			t.Errorf("on %v: %v", on, state)
		}
		for _, path := range []string{"/api/v1/discover/artists", "/api/v1/discover/albums"} {
			if got := read(t, w, path, secret); !reflect.DeepEqual(got["items"], []any{}) || got["total"] != 0.0 {
				t.Errorf("on %v %s: %v", on, path, got)
			}
		}
		if at, err := repos.NewDiscover(d).LastTried(); err != nil || !at.IsZero() {
			t.Errorf("searched by reading: %v %v", at, err)
		}
	}
}

// A token is needed, one that only reads is enough, and these take no post.
func TestAPIDiscoverRights(t *testing.T) {
	w, _ := discoverWorld(t, annID, deezerOnly)
	secret := tokenOf(t, w)
	for _, path := range []string{"/api/v1/discover", "/api/v1/discover/artists", "/api/v1/discover/albums"} {
		for _, wrong := range []string{"", "kontor_wrong"} {
			if res, _ := call(t, w, http.MethodGet, path, wrong, ""); res.StatusCode != http.StatusUnauthorized {
				t.Errorf("%s %q: %d", path, wrong, res.StatusCode)
			}
		}
		if res, _ := call(t, w, http.MethodPost, path, secret, ""); res.StatusCode != http.StatusMethodNotAllowed {
			t.Errorf("post %s: %d", path, res.StatusCode)
		}
	}
	if res, _ := call(t, w, http.MethodGet, "/api/v1/discover/albums?per_page=201", secret, ""); res.StatusCode != http.StatusBadRequest {
		t.Error(res.StatusCode)
	}
}

// A run asks about a few artists only: the state tells how many none of the
// sources has been asked about.
func TestAPIDiscoverNotAsked(t *testing.T) {
	const artists, perRun = 30, 25 // perRun as services/discover has it
	w, d := discoverWorld(t, annID, deezerOnly, discover.Named{Name: model.ServiceListenBrainz, Source: nobody{err: model.ErrKeyRefused}})
	secret := tokenOf(t, w)
	var more []model.Entry
	for i := 1; i < artists; i++ {
		name := fmt.Sprintf("Artist %02d", i)
		more = append(more, credit(name+"/One", name, fmt.Sprintf("aaaaaaaa-0000-0000-0000-%012d", 100+i), groupID(100+i)))
	}
	if err := repos.NewAlbums(d).Put(more); err != nil {
		t.Fatal(err)
	}
	notAsked := func(want float64) {
		t.Helper()
		if got := read(t, w, "/api/v1/discover", secret)["artists_not_asked"]; got != want {
			t.Errorf("artists_not_asked: %v, want %v", got, want)
		}
	}
	notAsked(artists)

	postLocation(t, w, "/entdecken/suchen", nil)
	// Long enough for a loaded machine.
	for end := time.Now().Add(time.Minute); read(t, w, "/api/v1/discover", secret)["searching"] != false; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("still searching")
		}
	}
	notAsked(artists - perRun)
}

// Without a MusicBrainz ID in the library the page lists nothing, and so does
// the API, whatever was found before.
func TestAPIDiscoverNoIDs(t *testing.T) {
	w, d := discoverWorld(t, "", deezerOnly)
	secret := tokenOf(t, w)
	if err := repos.NewDiscover(d).SetFound([]model.Similar{{Artist: model.Artist{ID: boID, Name: "Bo"}, Because: []string{"Ann"}}}); err != nil {
		t.Fatal(err)
	}
	if state := read(t, w, "/api/v1/discover", secret); state["no_artist_ids"] != true {
		t.Errorf("state: %v", state)
	}
	lists(t, w, "/api/v1/discover/artists", secret)
	lists(t, w, "/api/v1/discover/albums", secret)
}

// An artist whose albums were never asked for is not done.
func TestAPIDiscoverAlbumsNotAsked(t *testing.T) {
	w, d := discoverWorld(t, annID, deezerOnly)
	secret := tokenOf(t, w)
	if err := repos.NewDiscover(d).SetTried(model.ServiceDeezer, annID, repos.Tried{At: time.Now(), OK: true}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, w, "/api/v1/discover", secret)["artists_not_asked"]; got != 1.0 {
		t.Errorf("artists_not_asked: %v, want 1", got)
	}
}
