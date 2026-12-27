package web_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
	"kontor/internal/settings"
	"kontor/internal/testkit"
	"kontor/internal/wrkit"
)

const (
	compareID    = "11111111-2222-3333-4444-555555555555"
	compareAlbum = "/abgleich/Ann%20B/Fog%20%231"
	compareAsk   = "/abgleich-holen/Ann%20B/Fog%20%231"
)

// oneRelease answers every question with the same release.
type oneRelease model.Release

func (r oneRelease) Release(context.Context, string) (model.Release, error) {
	return model.Release(r), nil
}

// The page asks, lists what differs with a box each, and hands the picked
// rows to the preview of the tags.
func TestComparePage(t *testing.T) {
	d := testkit.Database(t)
	folders := testkit.Folders(t)
	for _, name := range []string{"1", "2"} {
		testkit.Audio(t, folders[model.RootLibrary]+"/Ann B/Fog #1/"+name+".flac",
			model.Tags{"ALBUM": {"Fog"}, "TITLE": {"Song " + name}, "TRACKNUMBER": {name}})
	}
	lib := library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t))
	release := oneRelease{ID: compareID, Tracks: []model.ReleaseTrack{
		{Tags: model.Tags{"ALBUM": {"Mist"}, "TITLE": {"Song 1"}, "TRACKNUMBER": {"1"}}},
		{Tags: model.Tags{"ALBUM": {"Mist"}, "TITLE": {"Song <2>"}, "TRACKNUMBER": {"2"}}},
	}}
	queue := jobs.New()
	work(t, queue)
	lib.UseJobs(queue, func() (int64, error) { return 0, nil })
	lib.UseReleases(release, settings.ArtistLanguage{}, plan.TagRules{})
	server, in := serveInbox(t, d, lib, folders, nil)
	if _, err := lib.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}

	_, body := get(t, server, compareAlbum, "de")
	if !strings.Contains(body, "nennt keinen Eintrag") || !strings.Contains(body, `action="`+compareAsk+`"`) {
		t.Fatalf("before asking:\n%s", body)
	}
	if code := post(t, server, compareAsk, url.Values{"release": {"no"}}, ""); code != http.StatusBadRequest {
		t.Errorf("nonsense: %d", code)
	}
	if code := post(t, server, compareAsk, url.Values{"release": {compareID}}, ""); code != http.StatusSeeOther {
		t.Fatalf("ask: %d", code)
	}
	until(t, func() bool {
		_, body = get(t, server, compareAlbum, "de")
		return strings.Contains(body, "Mist")
	})
	if !strings.Contains(body, `name="nimm" value="`) || !strings.Contains(body, "Song &lt;2&gt;") || !strings.Contains(body, "Ändern ist gerade nicht möglich") {
		t.Errorf("while read-only:\n%s", body)
	}
	locked(t, body)

	watching(t, in)
	until(t, queues[in].Serving)
	_, body = get(t, server, compareAlbum, "de")
	if strings.Count(body, "btn-accent") != 1 {
		t.Errorf("one yellow button:\n%s", body)
	}
	protects(t, server)
	keepsBoxes(t, server)
	_, body = get(t, server, compareAlbum, "de")

	form := editForm(body)
	form["nimm"] = nil
	picksNothing(t, server, form)
	for _, tag := range inputTag.FindAllString(body, -1) {
		if strings.Contains(tag, `name="nimm"`) {
			form.Add("nimm", inputText.FindStringSubmatch(tag)[1])
		}
	}
	if code := post(t, server, compareAlbum, form, ""); code != http.StatusSeeOther {
		t.Fatalf("take: %d", code)
	}
	until(t, func() bool {
		_, body = get(t, server, "/tags/Ann%20B/Fog%20%231", "de")
		return strings.Contains(body, "In die Dateien schreiben") && strings.Contains(body, "Mist")
	})
}

// locked: Enter on a box must not press a switch while read-only, so none can
// have the focus, and a switch must not clear them.
func locked(t *testing.T, body string) {
	t.Helper()
	for _, tag := range inputTag.FindAllString(body, -1) {
		if strings.Contains(tag, `name="nimm"`) && !strings.Contains(tag, "disabled") {
			t.Errorf("Enter protects a field while read-only: %s", tag)
		}
	}
	if strings.Contains(body, `name="stand"`) {
		t.Errorf("a switch would clear the locked boxes:\n%s", body)
	}
}

// picksNothing sends the form without a box and is told so.
func picksNothing(t *testing.T, server *httptest.Server, form url.Values) {
	t.Helper()
	_, at := postLocation(t, server, compareAlbum, form)
	if !strings.HasPrefix(at, compareAlbum+"?") {
		t.Fatalf("nothing picked: %s", at)
	}
	if _, body := get(t, server, at, "de"); !strings.Contains(body, "Nichts ausgewählt") {
		t.Errorf("nothing picked:\n%s", body)
	}
}

// protects switches the protection of a field on and off.
func protects(t *testing.T, server *httptest.Server) {
	t.Helper()
	const guard = "/abgleich-schutz/Ann%20B/Fog%20%231"
	if code := post(t, server, guard, url.Values{"schuetzen": {"ALBUM"}}, "cross-site"); code != http.StatusForbidden {
		t.Errorf("another site: %d", code)
	}
	if code := post(t, server, guard, url.Values{"schuetzen": {"ALBUM"}}, ""); code != http.StatusSeeOther {
		t.Errorf("protect: %d", code)
	}
	if _, body := get(t, server, compareAlbum, "de"); !strings.Contains(body, "geschützt") || !strings.Contains(body, `name="frei" value="ALBUM"`) || strings.Contains(body, `value="0.0"`) {
		t.Errorf("protected:\n%s", body)
	}
	if _, body := get(t, server, compareAlbum, "en"); !strings.Contains(body, "Unprotect") {
		t.Errorf("freeing reads as a release:\n%s", body)
	}
	if code := post(t, server, guard, url.Values{"frei": {"ALBUM"}}, ""); code != http.StatusSeeOther {
		t.Errorf("free: %d", code)
	}
}

// Protecting a field keeps the boxes the owner had cleared, without any script,
// and leaves no button once nothing can be picked.
func keepsBoxes(t *testing.T, server *httptest.Server) {
	t.Helper()
	const guard = "/abgleich-schutz/Ann%20B/Fog%20%231"
	_, body := get(t, server, compareAlbum, "de")
	if !strings.Contains(body, `form="wahl" formaction="`+guard+`"`) {
		t.Fatalf("protecting does not send the boxes:\n%s", body)
	}
	form := editForm(body)
	form["schuetzen"] = []string{"ALBUM"}
	form["nimm"] = nil
	for _, tag := range inputTag.FindAllString(body, -1) {
		if value := inputText.FindStringSubmatch(tag); strings.Contains(tag, `name="nimm"`) && value[1] != "1.0" {
			form.Add("nimm", value[1])
		}
	}
	if len(form["nimm"]) == 0 {
		t.Fatalf("one box alone:\n%s", body)
	}
	_, at := postLocation(t, server, guard, form)
	_, body = get(t, server, at, "de")
	for _, tag := range inputTag.FindAllString(body, -1) {
		if value := inputText.FindStringSubmatch(tag); strings.Contains(tag, `name="nimm"`) && strings.Contains(tag, "checked") == (value[1] == "1.0") {
			t.Errorf("box %s after protecting: %s", value[1], tag)
		}
	}

	var fields []string
	for _, found := range regexp.MustCompile(`name="schuetzen" value="([^"]+)"`).FindAllStringSubmatch(body, -1) {
		fields = append(fields, found[1])
		post(t, server, guard, url.Values{"schuetzen": {found[1]}}, "")
	}
	if _, body = get(t, server, compareAlbum, "de"); strings.Contains(body, "btn-accent") {
		t.Errorf("a button with nothing to pick:\n%s", body)
	}
	for _, field := range append(fields, "ALBUM") {
		post(t, server, guard, url.Values{"frei": {field}}, "")
	}
}

// A release with more tracks than files says how many lack one; one with
// fewer proposes nothing and asks for another.
func TestComparePageUnfit(t *testing.T) {
	d := testkit.Database(t)
	folders := testkit.Folders(t)
	for _, name := range []string{"1", "2"} {
		testkit.Audio(t, folders[model.RootLibrary]+"/Ann B/Fog #1/"+name+".flac",
			model.Tags{"ALBUM": {"Fog"}, "TITLE": {"Song " + name}, "TRACKNUMBER": {name}})
	}
	tracks := func(n int) (out oneRelease) {
		out.ID = compareID
		for i := 1; i <= n; i++ {
			number := strconv.Itoa(i)
			out.Tracks = append(out.Tracks, model.ReleaseTrack{Tags: model.Tags{"ALBUM": {"Fog"}, "TITLE": {"Song " + number}, "TRACKNUMBER": {number}}})
		}
		return out
	}

	for n, want := range map[int]string{3: "Titel des Eintrags ohne Datei: 1", 1: "Die Titel passen nicht zu diesem Eintrag"} {
		lib := library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t))
		queue := jobs.New()
		work(t, queue)
		lib.UseJobs(queue, func() (int64, error) { return 0, nil })
		lib.UseReleases(tracks(n), settings.ArtistLanguage{}, plan.TagRules{})
		server, _ := serveInbox(t, d, lib, folders, nil)
		if _, err := lib.Scan(context.Background()); err != nil {
			t.Fatal(err)
		}
		if code := post(t, server, compareAsk, url.Values{"release": {compareID}}, ""); code != http.StatusSeeOther {
			t.Fatalf("ask: %d", code)
		}
		var body string
		until(t, func() bool {
			_, body = get(t, server, compareAlbum, "de")
			return strings.Contains(body, "musicbrainz.org/release")
		})
		if !strings.Contains(body, want) {
			t.Errorf("%d tracks, no %q:\n%s", n, want, body)
		}
	}
}

// A row that would take a Latin name back to another script has its box clear;
// a tick the owner sets stays when he protects a field (T-02).
func TestComparePageHeld(t *testing.T) {
	d := testkit.Database(t)
	folders := testkit.Folders(t)
	testkit.Audio(t, folders[model.RootLibrary]+"/Ann B/Fog #1/1.flac",
		model.Tags{"ALBUM": {"Fog"}, "ARTIST": {"Joe Hisaishi"}, "TITLE": {"Song"}, "TRACKNUMBER": {"1"}})
	release, err := wrkit.ParseRelease([]byte(`{"id":"` + compareID + `","title":"Fog","media":[{"position":1,"tracks":[{"position":1,"title":"Song",
		"artist-credit":[{"name":"久石譲","artist":{"id":"joe","name":"久石譲","country":"JP"}}]}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	lib := library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t))
	queue := jobs.New()
	work(t, queue)
	lib.UseJobs(queue, func() (int64, error) { return 0, nil })
	lib.UseReleases(oneRelease(release), settings.DefaultArtistLanguage(), plan.TagRules{})
	server, in := serveInbox(t, d, lib, folders, nil)
	if _, err := lib.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	watching(t, in)
	until(t, queues[in].Serving)
	if code := post(t, server, compareAsk, url.Values{"release": {compareID}}, ""); code != http.StatusSeeOther {
		t.Fatalf("ask: %d", code)
	}
	var body string
	until(t, func() bool {
		_, body = get(t, server, compareAlbum, "de")
		return strings.Contains(body, "久石譲")
	})

	held := func(body string) (tag string) {
		for _, box := range inputTag.FindAllString(body, -1) {
			if strings.Contains(box, `name="nimm"`) && !strings.Contains(box, "checked") {
				tag = box
			}
		}
		return tag
	}
	box := held(body)
	if box == "" || !strings.Contains(body, "Kein englischer Name") {
		t.Fatalf("not held:\n%s", body)
	}
	form := editForm(body)
	form.Add("nimm", inputText.FindStringSubmatch(box)[1])
	form.Set("schuetzen", "TITLE")
	_, at := postLocation(t, server, "/abgleich-schutz/Ann%20B/Fog%20%231", form)
	_, body = get(t, server, at, "de")
	value := `name="nimm" value="` + inputText.FindStringSubmatch(box)[1] + `" checked`
	if !strings.Contains(body, value) {
		t.Errorf("the tick is gone, %s:\n%s", at, body)
	}
}
