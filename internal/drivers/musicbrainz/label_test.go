package musicbrainz

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"testing"

	"kontor/internal/model"
)

func TestLabelsAndSeries(t *testing.T) {
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		switch query := r.URL.Query().Get("query"); r.URL.Path + " " + query {
		case `/label "Harbour"`:
			w.Write([]byte(`{"labels": [{"id": "a", "name": "Harbour", "disambiguation": "UK", "country": "GB", "score": 100}]}`))
		case `/series "Harbour" AND type:"Release group series"`:
			w.Write([]byte(`{"series": [{"id": "b", "name": "Harbour nights", "score": 90}]}`))
		default:
			t.Errorf("asked %s for %s", r.URL.Path, query)
		}
	})

	labels, err := c.Labels(context.Background(), "Harbour")
	if want := []model.Artist{{ID: "a", Name: "Harbour", Comment: "UK", Country: "GB", Score: 100}}; err != nil || !reflect.DeepEqual(labels, want) {
		t.Errorf("%+v, %v", labels, err)
	}
	series, err := c.Series(context.Background(), "Harbour")
	if want := []model.Artist{{ID: "b", Name: "Harbour nights", Score: 90}}; err != nil || !reflect.DeepEqual(series, want) {
		t.Errorf("%+v, %v", series, err)
	}
	if _, err := c.Labels(context.Background(), " "); !errors.Is(err, errName) {
		t.Error("no name:", err)
	}
	if _, err := c.Series(context.Background(), ""); !errors.Is(err, errName) {
		t.Error("no name:", err)
	}
}

func TestSeriesGroups(t *testing.T) {
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/series/"+id || r.URL.Query().Get("inc") != "release-group-rels artist-credits" {
			t.Errorf("asked %s", r.URL)
		}
		w.Write([]byte(`{"relations": [{"target-type": "url"}, {"target-type": "release_group", "release_group": {"id": "g", "title": "Fog", "primary-type": "Album",
			"secondary-types": ["Soundtrack"], "first-release-date": "2010-09-29", "artist-credit": [{"name": "Ann", "joinphrase": " & "}, {"name": "Bo", "joinphrase": ""}]}}]}`))
	})
	got, err := c.SeriesGroups(context.Background(), id)
	want := []model.ReleaseGroup{{ID: "g", Title: "Fog", Type: "Album", Secondary: []string{"Soundtrack"}, FirstDate: "2010-09-29", Artist: "Ann & Bo"}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%+v, %v", got, err)
	}
	if _, err := c.SeriesGroups(context.Background(), "../release"); !errors.Is(err, ErrID) {
		t.Errorf("no ID: %v", err)
	}
}

// Several editions are one work, dated with the first of them.
func TestLabelReleases(t *testing.T) {
	pages := map[string]string{
		"0": `{"count": 3, "releases": [{"date": "2026-05-02", "artist-credit": [{"name": "Ann"}], "release-group": {"id": "g", "title": "Fog", "primary-type": "Album", "secondary-types": ["Soundtrack"]}},
			{"date": "2026-04", "artist-credit": [{"name": "Ann"}], "release-group": {"id": "g", "title": "Fog", "primary-type": "Album"}}]}`,
		"2": `{"count": 3, "releases": [{"date": "2026-12-23", "release-group": {"id": "h", "title": "Sea"}}]}`,
	}
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/release" || q.Get("query") != "laid:"+id+" AND date:[2026 TO *]" {
			t.Errorf("asked %s", r.URL)
		}
		w.Write([]byte(pages[q.Get("offset")]))
	})

	got, err := c.LabelReleases(context.Background(), id, "2026-04-01")
	want := []model.ReleaseGroup{{ID: "g", Title: "Fog", Type: "Album", FirstDate: "2026-04", Artist: "Ann"}, {ID: "h", Title: "Sea", FirstDate: "2026-12-23"}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%+v, %v", got, err)
	}
	for _, bad := range [][2]string{{"../x", "2026-01-01"}, {id, "soon"}} {
		if _, err := c.LabelReleases(context.Background(), bad[0], bad[1]); err == nil {
			t.Errorf("%q is taken", bad)
		}
	}
}
