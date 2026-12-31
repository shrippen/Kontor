package discogs

import (
	"context"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
)

type answer func(*http.Request) (int, string)

func (a answer) RoundTrip(req *http.Request) (*http.Response, error) {
	status, body := a(req)
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}, Request: req}, nil
}

// fog is made up, in the form of Discogs' documentation.
const fog = `{"id":12,"title":"Fog","country":"Japan","released":"1999-11-00","uri":"x",
"artists":[{"name":"Ann (2)","anv":"","join":"&"},{"name":"Bo Long","anv":"Bo","join":""}],
"labels":[{"name":"Sea (3)","catno":"S-1"},{"name":"Other","catno":"none"}],
"formats":[{"name":"Vinyl","qty":"2","descriptions":["LP","Album","Compilation"]},{"name":"CDr","qty":"1"}],
"identifiers":[{"type":"Matrix / Runout","value":"M"},{"type":"Barcode","value":"4 006381 333931"},{"type":"Barcode","value":"other"}],
"tracklist":[{"position":"","type_":"heading","title":"First Side","duration":""},
{"position":"A1","type_":"track","title":"One","duration":"3:45"},
{"position":"","type_":"index","title":"Suite","duration":"","sub_tracks":[{"position":"A2.a","type_":"track","title":"Part I","duration":""},{"position":"A2.b","type_":"track","title":"Part II","duration":"1:00:01"}]},
{"position":"B1","type_":"track","title":"Two","duration":"x","artists":[{"name":"Cy (4)"}]}]}`

func TestRelease(t *testing.T) {
	c := New(&http.Client{Transport: answer(func(req *http.Request) (int, string) {
		if req.URL.String() != "https://api.discogs.com/releases/12" || req.Header.Get("Authorization") != "Discogs token=hunter2" || req.Header.Get("User-Agent") == "" {
			t.Errorf("%s %v", req.URL, req.Header)
		}
		return http.StatusOK, fog
	})}, "hunter2")
	got, address, err := c.Release(context.Background(), 12)
	if err != nil || address != "https://www.discogs.com/release/12" {
		t.Fatal(address, err)
	}
	want := model.Draft{Title: "Fog", Artist: "Ann & Bo", Kind: model.KindAlbum, Secondary: []string{model.KindCompilation}, Date: "1999-11-00",
		Country: "JP", Barcode: "4 006381 333931", Label: "Sea", CatalogNumber: "S-1",
		Discs: []model.DraftDisc{{Format: `12" Vinyl`, Tracks: []model.DraftTrack{
			{Number: "A1", Title: "One", Artist: "Ann & Bo", Length: 225 * time.Second}, {Number: "A2.a", Title: "Part I", Artist: "Ann & Bo"},
			{Number: "A2.b", Title: "Part II", Artist: "Ann & Bo", Length: time.Hour + time.Second}, {Number: "B1", Title: "Two", Artist: "Cy"}}},
			{Format: `12" Vinyl`}, {Format: "CD-R"}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%+v", got)
	}
}

// No failure names the token.
func TestFailures(t *testing.T) {
	for status, want := range map[int]string{401: "token refused", 404: "no such release", 429: "too many", 500: "status 500", 200: "JSON"} {
		c := New(&http.Client{Transport: answer(func(*http.Request) (int, string) { return status, "" })}, "hunter2")
		_, _, err := c.Release(context.Background(), 12)
		if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%d: %v", status, err)
		}
	}
}

func TestID(t *testing.T) {
	for address, want := range map[string]int64{
		"https://www.discogs.com/release/12-Ann-Fog": 12, "https://www.discogs.com/de/release/12": 12, "http://discogs.com/Ann-Fog/release/12?x=1": 12,
		"https://www.discogs.com/master/12": 0, "https://example.org/release/12": 0, "https://www.discogs.com.example.org/release/12": 0, "release/12": 0, "": 0,
	} {
		if got, err := ID(address); got != want || (err == nil) != (want != 0) {
			t.Errorf("%s: %d %v", address, got, err)
		}
	}
}

// Files count as one medium, a box is none; the first plain barcode counts.
func TestMedia(t *testing.T) {
	for formats, want := range map[string][]model.DraftDisc{
		`{"name":"File","qty":"12"}`:                             {{Format: "Digital Media"}},
		`{"name":"Box Set","qty":"1"},{"name":"CD","qty":"2"}`:   {{Format: "CD"}, {Format: "CD"}},
		`{"name":"All Media","qty":"1"},{"name":"CD","qty":"1"}`: {{Format: "CD"}},
	} {
		c := New(&http.Client{Transport: answer(func(*http.Request) (int, string) {
			return http.StatusOK, `{"formats":[` + formats + `],"identifiers":[{"type":"Barcode","value":"T4988006173590 (scan)"},{"type":"Barcode","value":"4988006173590"},{"type":"Barcode","value":"4006381333931"}]}`
		})}, "hunter2")
		got, _, err := c.Release(context.Background(), 12)
		if err != nil || !reflect.DeepEqual(got.Discs, want) || got.Barcode != "4988006173590" {
			t.Errorf("%s: %+v %v", formats, got, err)
		}
	}
}

// The pages know this error by its words (web/plain.go).
func TestBusyWords(t *testing.T) {
	c := New(&http.Client{Transport: answer(func(*http.Request) (int, string) { return http.StatusTooManyRequests, "" })}, "token")
	if _, _, err := c.Release(context.Background(), 12); err == nil || err.Error() != "discogs release 12: too many requests" {
		t.Error(err)
	}
}
