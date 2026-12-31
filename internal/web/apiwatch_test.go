package web_test

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/repos"
)

const (
	watchedAPI = "/api/v1/watched"
	hiddenAPI  = "/api/v1/discover/hidden"
)

func suggestions(t *testing.T) (*httptest.Server, *sql.DB) {
	t.Helper()
	return discoverWorld(t, annID, deezerOnly)
}

// posts wants each body answered with this status.
func posts(t *testing.T, server *httptest.Server, path, secret string, want int, bodies ...string) {
	t.Helper()
	for _, body := range bodies {
		if res, got := call(t, server, http.MethodPost, path, secret, body); res.StatusCode != want {
			t.Errorf("%s %.80s: %d %v, want %d", path, body, res.StatusCode, got, want)
		}
	}
}

// A script watches a suggested artist. Watched already, the owner's settings
// stay.
func TestAPIWatch(t *testing.T) {
	w, d := suggestions(t)
	writer, store := writerOf(t, w), repos.NewWatched(d)

	posts(t, w, watchedAPI, writer, http.StatusOK, `{"id": "`+boID+`", "name": "Bo"}`)
	all, err := store.All()
	if err != nil || len(all) != 1 || all[0].ID != boID || all[0].Name != "Bo" || all[0].Kind != model.WatchArtist || all[0].Mode != model.WatchTell {
		t.Fatalf("watched: %v %v", all, err)
	}

	own := all[0]
	own.Since, own.Mode = "2001-02-03", model.WatchFetch
	if err := store.SetProfile(own); err != nil {
		t.Fatal(err)
	}
	posts(t, w, watchedAPI, writer, http.StatusOK, `{"id": "`+boID+`", "name": "Other"}`)
	if all, err = store.All(); err != nil || len(all) != 1 || all[0].Name != "Bo" || all[0].Since != own.Since || all[0].Mode != own.Mode {
		t.Errorf("watched again: %v %v", all, err)
	}
}

// A script puts aside what GET lists, an artist without an ID too.
func TestAPIHide(t *testing.T) {
	w, d := suggestions(t)
	writer := writerOf(t, w)
	album := `{"kind": "album", "id": "` + groupID(2) + `", "name": "Old Fog"}`

	posts(t, w, hiddenAPI, writer, http.StatusOK, album, album, `{"kind": "artist", "id": "", "name": "Nameless"}`)
	got, err := repos.NewDiscover(d).Hidden()
	want := []model.Hidden{{Kind: model.HiddenAlbum, ID: groupID(2), Name: "Old Fog"}, {Kind: model.HiddenArtist, Name: "Nameless"}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("hidden: %v %v", got, err)
	}
}

// Anything else is refused and writes nothing.
func TestAPIWatchRefused(t *testing.T) {
	w, d := suggestions(t)
	reader, writer := tokenOf(t, w), writerOf(t, w)
	long := strings.Repeat("x", 5000)

	for path, good := range map[string]string{
		watchedAPI: `{"id": "` + boID + `", "name": "Bo"}`,
		hiddenAPI:  `{"kind": "artist", "id": "` + boID + `", "name": "Bo"}`,
	} {
		posts(t, w, path, reader, http.StatusForbidden, good)
		posts(t, w, path, "", http.StatusUnauthorized, good)
		posts(t, w, path, writer, http.StatusBadRequest, "", "{", "[]", good+"x", good+good,
			strings.Replace(good, "{", `{"mode": "fetch", `, 1), strings.Replace(good, "Bo", long, 1), strings.Replace(good, boID, "x", 1))
		if res, _ := call(t, w, http.MethodGet, path, writer, ""); res.StatusCode != http.StatusMethodNotAllowed {
			t.Errorf("get %s: %d", path, res.StatusCode)
		}
	}
	posts(t, w, hiddenAPI, writer, http.StatusBadRequest, `{"kind": "label", "id": "`+boID+`", "name": "Bo"}`,
		`{"kind": "album", "id": "", "name": "Old Fog"}`)

	watched, err := repos.NewWatched(d).All()
	hidden, more := repos.NewDiscover(d).Hidden()
	if err != nil || more != nil || len(watched) != 0 || len(hidden) != 0 {
		t.Errorf("written: %v %v %v %v", watched, hidden, err, more)
	}
}

// A browser sends a control character back changed, and "show again" would
// miss the row: such names are refused, space around one is cut.
func TestAPIWatchNames(t *testing.T) {
	w, d := suggestions(t)
	writer := writerOf(t, w)

	for _, name := range []string{`c\nd`, `c\r\nd`, `c\u0000d`, `c\td`, `c\u007fd`} {
		posts(t, w, watchedAPI, writer, http.StatusBadRequest, `{"id": "`+boID+`", "name": "`+name+`"}`)
		posts(t, w, hiddenAPI, writer, http.StatusBadRequest, `{"kind": "artist", "id": "", "name": "`+name+`"}`)
	}
	posts(t, w, hiddenAPI, writer, http.StatusBadRequest, `{"kind": "album", "id": "`+groupID(2)+`"}`,
		`{"kind": "artist", "id": "`+boID+`", "name": "  "}`)

	posts(t, w, watchedAPI, writer, http.StatusOK, `{"id": "`+boID+`", "name": " "}`, `{"id": "`+annID+`", "name": " Ann \n"}`)
	posts(t, w, hiddenAPI, writer, http.StatusOK, `{"kind": "artist", "id": "", "name": "\t Nameless "}`)

	watched, err := repos.NewWatched(d).All()
	names := map[string]string{}
	for _, one := range watched {
		names[one.ID] = one.Name
	}
	// Without a name the ID stands in, as for the button.
	if want := map[string]string{boID: boID, annID: "Ann"}; err != nil || !reflect.DeepEqual(names, want) {
		t.Errorf("watched: %v %v", names, err)
	}
	hidden, err := repos.NewDiscover(d).Hidden()
	if want := []model.Hidden{{Kind: model.HiddenArtist, Name: "Nameless"}}; err != nil || !reflect.DeepEqual(hidden, want) {
		t.Errorf("hidden: %q %v", hidden, err)
	}
}
