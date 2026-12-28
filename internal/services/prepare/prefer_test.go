package prepare

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/settings"
	"kontor/internal/testkit"
)

const (
	firstID  = "11111111-0000-0000-0000-000000000000"
	secondID = "22222222-0000-0000-0000-000000000000"
	thirdID  = "33333333-0000-0000-0000-000000000000" // only the group names it
	groupID  = "99999999-0000-0000-0000-000000000000"
)

// pressing is an edition the fake MusicBrainz has.
type pressing struct{ title, date, country string }

func (e pressing) json(id string) string {
	return fmt.Sprintf(`{"id":%q,"title":%q,"date":%q,"country":%q,"status":"Official",
		"release-group":{"id":%q},"artist-credit":[{"name":"Ann","artist":{"id":"ann","name":"Ann"}}],
		"media":[{"position":1,"format":"CD","track-count":2,"tracks":[{"position":1,"title":"One"},{"position":2,"title":"Two"}]}]}`,
		id, e.title, e.date, e.country, groupID)
}

// editionsOf is a planner whose search finds the releases hits, in this order;
// their group holds all of them. Without a group it cannot be asked for.
func editionsOf(t *testing.T, all map[string]pressing, hits []string, group bool, tags model.Tags) (*Planner, *int) {
	t.Helper()
	asked := 0
	srv := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, in *http.Request) {
		if id := path.Base(in.URL.Path); id != "release" {
			_, _ = out.Write([]byte(all[id].json(id)))
			return
		}
		var listed []string
		if in.URL.Query().Get("release-group") == "" {
			for _, id := range hits {
				listed = append(listed, `{"id":"`+id+`","title":"Fog","track-count":2}`)
			}
		} else {
			asked++
			if !group {
				http.Error(out, "no", http.StatusForbidden)
				return
			}
			for id, e := range all {
				listed = append(listed, e.json(id))
			}
		}
		_, _ = out.Write([]byte(`{"releases":[` + strings.Join(listed, ",") + `]}`))
	}))
	t.Cleanup(srv.Close)

	folders := testkit.Folders(t)
	for n, title := range []string{"One", "Two"} {
		file := model.Tags{model.TagAlbum: {"Fog"}, model.TagAlbumArtist: {"Ann"}, model.TagTitle: {title}, model.TagTrack: {fmt.Sprint(n + 1)}}
		for name, values := range tags {
			file[name] = values
		}
		testkit.Audio(t, filepath.Join(folders[model.RootInbox], "auto/Fog", title+".flac"), file)
	}
	rules := Rules{Sure: 95, Prefer: settings.PreferRelease{Status: []string{"Official"}, Date: settings.DateEarliest}}
	return &Planner{folders: folders, mb: testkit.Unpaced(musicbrainz.New(srv.URL, "test")), rules: rules}, &asked
}

// Among editions that match alike the preference decides, not the order of
// MusicBrainz (#275); those that stay equal but differ are not sure.
func TestPreferredEdition(t *testing.T) {
	old := pressing{"Fog", "2000", "DE"}
	new := pressing{"Fog", "2010", "DE"}
	abroad := pressing{"Fog", "2000", "JP"}
	worse := pressing{"Fog at Night", "1990", "DE"}
	both := []string{firstID, secondID}

	for name, c := range map[string]struct {
		all   map[string]pressing
		hits  []string
		group bool
		tags  model.Tags
		best  string
		tied  bool
	}{
		"earlier":            {map[string]pressing{firstID: new, secondID: old}, both, true, nil, secondID, false},
		"from the group":     {map[string]pressing{firstID: new, secondID: new, thirdID: old}, both, true, nil, thirdID, false},
		"group not to ask":   {map[string]pressing{firstID: new, secondID: old, thirdID: old}, both, false, nil, secondID, false},
		"named by the files": {map[string]pressing{firstID: new, secondID: old}, both, true, model.Tags{model.TagReleaseID: {firstID}}, firstID, false},
		"worse stays behind": {map[string]pressing{firstID: worse, secondID: new}, both, true, nil, secondID, false},
		"tied":               {map[string]pressing{firstID: old, secondID: abroad}, both, true, nil, firstID, true},
		"tied, reversed":     {map[string]pressing{firstID: old, secondID: abroad}, []string{secondID, firstID}, true, nil, secondID, true},
		"written alike":      {map[string]pressing{firstID: old, secondID: old}, []string{secondID, firstID}, true, nil, firstID, false},
	} {
		// The report says so where only the preference put it first (#291).
		preferred := !c.tied && !slices.Contains([]string{"written alike", "worse stays behind", "named by the files"}, name)
		t.Run(name, func(t *testing.T) {
			p, asked := editionsOf(t, c.all, c.hits, c.group, c.tags)
			found, _, err := p.Look(context.Background(), "auto/Fog", "", nil, AskAnew)
			if err != nil || len(found) == 0 {
				t.Fatalf("%+v %v", found, err)
			}
			best := found[0]
			if best.ReleaseID != c.best || best.Tied != c.tied || SureOne(best, 95) == c.tied {
				t.Errorf("best %s tied %v: %+v", best.ReleaseID, best.Tied, found)
			}
			if best.Preferred != preferred {
				t.Errorf("preferred %v: %+v", best.Preferred, found)
			}
			if best.Named != (name == "named by the files") {
				t.Errorf("named %v: %+v", best.Named, found)
			}
			if *asked != 1 || best.Title == "" || best.Artist != "Ann" {
				t.Errorf("asked %d times, %q by %q", *asked, best.Title, best.Artist)
			}
		})
	}
}

// What the owner's tag rules keep out of the files makes no tie.
func TestTiedByTagRules(t *testing.T) {
	all := map[string]pressing{firstID: {"Fog", "2000", "DE"}, secondID: {"Fog", "2000", "JP"}}
	for name, c := range map[string]struct {
		rules settings.Tags
		file  model.Tags
		tied  bool
	}{
		"written":            {settings.Tags{}, nil, true},
		"ignored":            {settings.Tags{Ignore: []string{model.TagReleaseCountry}}, nil, false},
		"removed":            {settings.Tags{Remove: []string{model.TagReleaseCountry}}, nil, false},
		"kept, there":        {settings.Tags{Keep: []string{model.TagReleaseCountry}}, model.Tags{model.TagReleaseCountry: {"XW"}}, false},
		"kept, to be filled": {settings.Tags{Keep: []string{model.TagReleaseCountry}}, nil, true},
	} {
		t.Run(name, func(t *testing.T) {
			p, _ := editionsOf(t, all, []string{secondID, firstID}, true, c.file)
			rules, err := plan.NewTagRules(c.rules)
			if err != nil {
				t.Fatal(err)
			}
			p.rules.Tags = rules
			found, _, err := p.Look(context.Background(), "auto/Fog", "", nil, AskAnew)
			if err != nil || len(found) != 2 {
				t.Fatalf("%+v %v", found, err)
			}
			want := firstID
			if c.tied {
				want = secondID
			}
			if found[0].ReleaseID != want || found[0].Tied != c.tied {
				t.Errorf("best %s tied %v", found[0].ReleaseID, found[0].Tied)
			}
		})
	}
}

// Editions left unloaded that are preferred as much as the best one leave it
// open; those preferred less do not.
func TestEditionsBeyond(t *testing.T) {
	for name, later := range map[string]bool{"as much preferred": false, "preferred less": true} {
		t.Run(name, func(t *testing.T) {
			all := map[string]pressing{}
			for n := 1; n <= 8; n++ {
				e := pressing{"Fog", "2000", "DE"}
				if later && n > 6 {
					e.date = "2010"
				}
				all[fmt.Sprintf("%d0000000-0000-0000-0000-000000000000", n)] = e
			}
			hit := "10000000-0000-0000-0000-000000000000"
			p, _ := editionsOf(t, all, []string{hit}, true, nil)
			found, _, err := p.Look(context.Background(), "auto/Fog", "", nil, AskAnew)
			if err != nil || len(found) != 1+mostEditions || found[0].Tied == later {
				t.Errorf("%+v %v", found, err)
			}
		})
	}
}

// The group of a best release that is not sure is not asked for.
func TestEditionsUnasked(t *testing.T) {
	p, asked := editionsOf(t, map[string]pressing{firstID: {"Another Name Entirely", "2000", "DE"}}, []string{firstID}, true, nil)
	if _, _, err := p.Look(context.Background(), "auto/Fog", "", nil, AskAnew); err != nil || *asked != 0 {
		t.Errorf("asked %d times, %v", *asked, err)
	}
}

// Editions with another title match worse: many of them, though preferred, do
// not hold back the one the files name, nor keep one of its title from being
// loaded.
func TestEditionsBeyondTitle(t *testing.T) {
	const hit, twin = "10000000-0000-0000-0000-000000000000", "90000000-0000-0000-0000-000000000000"
	const title = "Fog (2018 Remaster)"
	all := map[string]pressing{hit: {title, "2018", "DE"}}
	for n := 2; n <= 7; n++ {
		all[fmt.Sprintf("%d0000000-0000-0000-0000-000000000000", n)] = pressing{"Fog", "2000", "DE"}
	}
	look := func() []model.Candidate {
		p, _ := editionsOf(t, all, []string{hit}, true, model.Tags{model.TagAlbum: {title}})
		found, _, err := p.Look(context.Background(), "auto/Fog", "", nil, AskAnew)
		if err != nil {
			t.Fatal(err)
		}
		return found
	}

	if found := look(); found[0].ReleaseID != hit || found[0].Tied {
		t.Errorf("held back: %+v", found)
	}
	all[twin] = pressing{title, "2017", "DE"}
	if found := look(); found[0].ReleaseID != twin {
		t.Errorf("not loaded: %+v", found)
	}
}

// A title written with other signs or letters is the same: the preferred
// edition is loaded among many.
func TestEditionsTitleWritten(t *testing.T) {
	const hit, first = "10000000-0000-0000-0000-000000000000", "90000000-0000-0000-0000-000000000000"
	for _, title := range []string{"Rock \u2019n\u2019 Fog", "Rock 'N' Fog"} {
		all := map[string]pressing{hit: {"Rock 'n' Fog", "2018", "DE"}, first: {title, "2000", "DE"}}
		for n := 2; n <= 6; n++ {
			all[fmt.Sprintf("%d0000000-0000-0000-0000-000000000000", n)] = pressing{"Rock 'n' Fog", "2019", "DE"}
		}
		p, _ := editionsOf(t, all, []string{hit}, true, model.Tags{model.TagAlbum: {"Rock 'n' Fog"}})
		found, _, err := p.Look(context.Background(), "auto/Fog", "", nil, AskAnew)
		if err != nil || found[0].ReleaseID != first {
			t.Errorf("%s: %+v %v", title, found, err)
		}
	}
}
