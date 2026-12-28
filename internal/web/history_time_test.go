package web_test

import (
	"database/sql"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// addedAt stores an applied change of Ann/Fog, planned and ended at these times.
func addedAt(t *testing.T, d *sql.DB, c model.Change, planned, ended time.Time) {
	t.Helper()
	c.State, c.Folder, c.Created = model.StateApplied, "Ann/Fog", planned
	id, err := repos.NewChanges(d).Add(c)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec("UPDATE changes SET ended = ? WHERE id = ?", ended.Unix(), id); err != nil {
		t.Fatal(err)
	}
}

func historySite(t *testing.T, d *sql.DB) func(path string) string {
	t.Helper()
	albums := repos.NewAlbums(d)
	if err := albums.Put([]model.Entry{{Album: model.Album{Folder: "Ann/Fog", Title: "Fog", Artist: "Ann"}}}); err != nil {
		t.Fatal(err)
	}
	folders := testkit.Folders(t)
	server, in := serveInbox(t, d, library.New(albums, repos.NewMark(d), folders, rules(t)), folders, nil)
	watching(t, in)
	until(t, queues[in].Serving)
	return func(path string) string {
		_, body := get(t, server, path, "de")
		return body
	}
}

func stepWrite(rel string) model.Step {
	at := model.Place{Root: model.RootLibrary, Rel: rel}
	return model.Step{Kind: model.StepWrite, From: at, To: at}
}

func stepAside(rel string) model.Step {
	return model.Step{Kind: model.StepMove, From: model.Place{Root: model.RootLibrary, Rel: rel},
		To: model.Place{Root: model.RootTrash, Rel: "x/library/" + rel}}
}

// The history says when a change ended, not when its preview was made, and
// orders by that.
func TestHistoryEndTime(t *testing.T) {
	d := testkit.Database(t)
	now := time.Now()
	noon := time.Date(now.Year(), now.Month(), now.Day(), 12, 0, 0, 0, time.Local)
	planned, ended := noon.AddDate(0, 0, -5), noon.AddDate(0, 0, -1)
	// Change 1 was planned first and carried out last.
	addedAt(t, d, model.Change{Kind: model.ChangeImport, Origin: model.OriginOwner, Title: "fog", Report: &model.ImportReport{Why: model.ChoiceSure}}, planned, ended)
	addedAt(t, d, model.Change{Kind: model.ChangeText, Title: "Fog"}, planned.Add(time.Hour), planned.Add(2*time.Hour))
	page := historySite(t, d)

	clock := ended.Format("15:04")
	for _, path := range []string{"/verlauf", "/album/Ann/Fog?reiter=verlauf"} {
		body := page(path)
		first, second := strings.Index(body, `href="/verlauf/1"`), strings.Index(body, `href="/verlauf/2"`)
		if first < 0 || second < first {
			t.Errorf("%s: not ordered by the end: %d %d", path, first, second)
		}
		if !strings.Contains(body, "Gestern") || !strings.Contains(body, "<small>"+clock) {
			t.Errorf("%s: not yesterday %s:\n%s", path, clock, body)
		}
	}
	one := page("/verlauf/1")
	if !strings.Contains(one, "Gestern, "+clock) || !strings.Contains(one, "Vorschau vom "+planned.Format("02.01.2006")) {
		t.Errorf("page of the change:\n%s", one)
	}
	if body := page("/album/Ann/Fog"); !strings.Contains(body, "Von dir eingelagert am "+ended.Format("02.01.2006 15:04")) {
		t.Errorf("how the album came in:\n%s", body)
	}
}

// Of a change that is stuck, or ended before Kontor kept when, only the time of
// its preview is known: the line says so.
func TestHistoryNoEnd(t *testing.T) {
	d := testkit.Database(t)
	addedAt(t, d, model.Change{Kind: model.ChangeText, Title: "Fog"}, time.Now(), time.Unix(0, 0))
	page := historySite(t, d)
	for _, path := range []string{"/verlauf", "/verlauf/1"} {
		if body := page(path); !strings.Contains(body, ">Vorschau: ") {
			t.Errorf("%s takes the time of the preview for the end:\n%s", path, body)
		}
	}
}

// Where there is no button for something the reader cannot see, the line says
// why.
func TestHistoryWhyInList(t *testing.T) {
	d := testkit.Database(t)
	changed(t, d)
	addedAt(t, d, model.Change{Kind: model.ChangePicture, Title: "Fog", Steps: []model.Step{stepWrite("Ann/Fog/cover.jpg")}}, time.Now(), time.Now())
	page := historySite(t, d)

	body := page("/verlauf")
	if !strings.Contains(body, `Erst zurück: <a href="/verlauf/2" data-first>Cover von Fog hinzugefügt</a>`) {
		t.Errorf("no reason in the line:\n%s", body)
	}
}

// A picture where there was none is added, not replaced.
func TestHistoryPictureAdded(t *testing.T) {
	for want, steps := range map[string][]model.Step{
		"Cover von Fog hinzugefügt": {stepWrite("Ann/Fog/cover.jpg")},
		"Cover von Fog ersetzt":     {stepAside("Ann/Fog/folder.jpg"), stepWrite("Ann/Fog/cover.jpg")},
		"Bild von Fog hinzugefügt":  {stepWrite("Ann/artist.jpg")},
		"Bild von Fog ersetzt":      {stepAside("Ann/artist.jpg"), stepWrite("Ann/artist.jpg")},
	} {
		d := testkit.Database(t)
		addedAt(t, d, model.Change{Kind: model.ChangePicture, Title: "Fog", Steps: steps}, time.Now(), time.Now())
		if body := historySite(t, d)("/verlauf"); !strings.Contains(body, want) {
			t.Errorf("no %q:\n%s", want, body)
		}
	}
}
