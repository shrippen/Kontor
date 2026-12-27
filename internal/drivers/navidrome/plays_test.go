package navidrome

import (
	"context"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"kontor/internal/model"
)

// The played albums come page by page until one is not full.
func TestPlays(t *testing.T) {
	var offsets []string
	full := strings.Repeat(`{"artist":"Ann","playCount":2},`, pageAlbums-1) + `{"artist":"Ann","playCount":2}`
	s := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/rest/getAlbumList2" || r.Form.Get("type") != "frequent" || r.Form.Get("size") != "500" {
			t.Error(r.URL.Path, r.Form)
		}
		offsets = append(offsets, r.Form.Get("offset"))
		albums := full
		if len(offsets) == 2 {
			albums = `{"artist":"Bo","playCount":7}`
		}
		io.WriteString(w, `{"subsonic-response":{"status":"ok","albumList2":{"album":[`+albums+`]}}}`)
	})

	got, err := New(s.URL, "ann", password, 1).Plays(context.Background())
	if err != nil || len(got) != pageAlbums+1 || got[pageAlbums] != (model.Played{Artist: "Bo", Plays: 7}) || !slices.Equal(offsets, []string{"0", "500"}) {
		t.Error(len(got), offsets, err)
	}
}

func TestPlaysFail(t *testing.T) {
	s := serve(t, answer(`{"subsonic-response":{"status":"failed","error":{"code":40}}}`))
	got, err := New(s.URL, "ann", password, 1).Plays(context.Background())
	if err == nil || got != nil {
		t.Fatal(got, err)
	}
	s.clean(t, err)
}
