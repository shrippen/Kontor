package web_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// trashed stores an applied deletion from the inbox, as change 1.
func trashed(t *testing.T, d *repos.Changes) {
	t.Helper()
	step := model.Step{Kind: model.StepMove, From: model.Place{Root: model.RootInbox, Rel: "auto/fog/1.flac"}, To: model.Place{Root: model.RootTrash, Rel: "now-inbox/auto/fog/1.flac"}}
	c := model.Change{Kind: model.ChangeShelve, State: model.StateApplied, Title: "fog", Folder: "auto/fog", Created: time.Now(), Steps: []model.Step{step}}
	if _, err := d.Add(c); err != nil {
		t.Fatal(err)
	}
}

// The page lists what lies in the trash, says where that is, and links from the
// maintenance; putting back asks first, as the history does.
func TestTrashPage(t *testing.T) {
	d := testkit.Database(t)
	trashed(t, repos.NewChanges(d))
	folders := testkit.Folders(t)
	server, in := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)

	code, body := get(t, server, "/papierkorb", "de")
	for _, want := range []string{"Im Eingang gelöscht", "Kontor leert nichts", "nur gelesen", folders[model.RootTrash]} {
		if code != http.StatusOK || !strings.Contains(body, want) {
			t.Errorf("%d, %q missing:\n%s", code, want, body)
		}
	}
	if _, body := get(t, server, "/wartung", "de"); !strings.Contains(body, `href="/papierkorb"`) {
		t.Error("no link on the maintenance page")
	}

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go queues[in].Serve(ctx)
	until(t, queues[in].Serving)
	_, body = get(t, server, "/papierkorb?grund=deleted", "en")
	for _, want := range []string{"Deleted from the inbox", `action="/verlauf/1/zuruecknehmen"`, "Put back", "returns the folder"} {
		if !strings.Contains(body, want) {
			t.Errorf("%q missing:\n%s", want, body)
		}
	}
	if _, body := get(t, server, "/papierkorb?grund=edited", "de"); strings.Contains(body, "/verlauf/1/zuruecknehmen") || !strings.Contains(body, "Mit diesem Grund") {
		t.Errorf("filter:\n%s", body)
	}
}
