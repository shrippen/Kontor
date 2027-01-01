package web_test

import (
	"context"
	"database/sql"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// moveSite serves an album with a move left over, its runs served or not, as
// read-only they are not.
func moveSite(t *testing.T, mode writing) (*httptest.Server, *jobs.Queue) {
	t.Helper()
	d, folders := testkit.Database(t), testkit.Folders(t)
	testkit.Audio(t, folders[model.RootLibrary]+"/Ann/Fog/01.flac", model.Tags{"ALBUM": {"Fog"}, "ALBUMARTIST": {"Ann"}, "TITLE": {"One"}})
	testkit.Audio(t, folders[model.RootLibrary]+"/Ann/Tide/01.flac", model.Tags{"ALBUM": {"Tide"}, "ALBUMARTIST": {"ANN"}, "TITLE": {"Two"}})
	lib := library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t))
	care := albumCareOf(t, d, lib, folders)
	if _, err := lib.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	server, _ := serveInbox(t, d, lib, folders, nil)
	runs := jobs.New()
	care.UseRuns(repos.NewChanges(d), runs)
	leftOver(t, d)
	if mode == readWrite {
		serveRuns(t, runs)
	}
	post(t, server, "/auswahl", url.Values{"album": {"Ann/Fog"}, "wie": {"dazu"}}, "same-origin")
	return server, runs
}

// serveRuns works off the runs over many albums, as when writing is allowed.
func serveRuns(t *testing.T, runs *jobs.Queue) {
	t.Helper()
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { runs.Serve(ctx); close(done) }()
	t.Cleanup(func() { stop(); <-done })
	until(t, runs.Serving)
}

// leftOver stores a move that stopped before its album.
func leftOver(t *testing.T, d *sql.DB) {
	t.Helper()
	move := model.Relocating{Run: 1, Seq: 1, Folder: "Ann/Fog", Title: "Fog", State: model.MoveWaiting}
	if err := repos.NewChanges(d).SetMoves([]model.Relocating{move}); err != nil {
		t.Fatal(err)
	}
}

// Read-only no page offers to move albums, or to go on with a move.
func TestReadOnlyNoMove(t *testing.T) {
	pages := map[string][]string{
		"/album/Ann/Fog":        {`action="/umzug"`},
		"/bibliothek?auswahl=1": {`action="/umzug"`},
		"/wartung?art=folder":   {`action="/umzug"`},
		"/einstellungen/pfade":  {`action="/umzug"`},
		"/durchgang":            {`action="/umzug/weiter"`, `action="/umzug/verwerfen"`},
	}
	for mode, want := range map[writing]bool{readOnly: false, readWrite: true} {
		server, _ := moveSite(t, mode)
		for path, forms := range pages {
			body := page(t, server, path)
			for _, form := range forms {
				if strings.Contains(body, form) != want {
					t.Errorf("%s, %s: %s there: %t", mode, path, form, !want)
				}
			}
		}
	}
}

// While a run goes on no page says that the switch is on.
func TestRunningNotReadOnly(t *testing.T) {
	server, runs := moveSite(t, readWrite)
	wait := func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }
	if err := runs.Add(jobs.Job{Kind: "library.many.run", Run: wait}); err != nil {
		t.Fatal(err)
	}
	for path, form := range map[string]string{
		"/album/Ann/Fog": "/umzug", "/bibliothek?auswahl=1": "/umzug", "/wartung?art=folder": "/umzug", "/einstellungen/pfade": "/umzug",
		"/auswahl/tags": "/auswahl/tags", "/wartung/schreibweisen": "/wartung/schreibweisen",
	} {
		body := page(t, server, path)
		if strings.Contains(body, "Nur-Lesen-Schalter ist an") || !strings.Contains(body, `action="`+form+`"`) {
			t.Errorf("%s: no form, or called read-only", path)
		}
	}
}

// Read-only the rules can still be tried: only the move is refused.
func TestReadOnlyRulesSay(t *testing.T) {
	server, _ := moveSite(t, readOnly)
	if body := page(t, server, "/einstellungen/pfade"); !strings.Contains(body, "Umziehen ist gerade nicht möglich") {
		t.Error("the page does not say what is refused")
	}
}

// Read-only the sure texts a search over many albums found cannot be written.
func TestReadOnlyNoSureWrite(t *testing.T) {
	const at, write = "/auswahl/liedtexte", `action="/auswahl/liedtexte/schreiben"`
	const album = bare + "Wind" // lyricsOf knows a sure text for it
	for mode, want := range map[writing]bool{readOnly: false, readWrite: true} {
		d, folders := testkit.Database(t), testkit.Folders(t)
		testkit.Audio(t, folders[model.RootLibrary]+"/"+album+"/Harbour.flac",
			model.Tags{"ALBUM": {album}, "ALBUMARTIST": {"Ann"}, "ARTIST": {"Ann"}, "TITLE": {"Harbour"}})
		lib := library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t))
		care := albumCareOf(t, d, lib, folders)
		if _, err := lib.Scan(context.Background()); err != nil {
			t.Fatal(err)
		}
		server, _ := serveInbox(t, d, lib, folders, nil)
		runs := jobs.New()
		care.UseRuns(repos.NewChanges(d), runs)
		if mode == readWrite {
			serveRuns(t, runs)
		}
		post(t, server, "/auswahl", url.Values{"album": {album}, "wie": {"dazu"}}, "same-origin")
		post(t, server, at, url.Values{}, "same-origin")
		until(t, searched(t, server, "Gefundene Texte: 1."))

		body := page(t, server, at)
		if strings.Contains(body, write) != want || strings.Contains(body, "Ändern ist gerade nicht möglich") == want {
			t.Errorf("%s: button to write there: %t", mode, !want)
		}
	}
}
