package web_test

import (
	"context"
	"net/http"
	"reflect"
	"testing"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
)

// The API tells the same work as the page (A-06): Kontor's own runs too.
func TestAPIJobsChores(t *testing.T) {
	d, _, lib := oneAlbum(t)
	keep(t, choresAt, d, []model.Chore{model.ChoreSound, model.ChoreBackup})
	server := serve(t, d, lib)

	_, got := call(t, server, http.MethodGet, "/api/v1/jobs", tokenOf(t, server), "")
	if want := []any{"sound", "backup"}; !reflect.DeepEqual(got["chores"], want) {
		t.Errorf("chores: %v, want %v", got["chores"], want)
	}
}

// Downloads in line are told, without their names.
func TestAPIJobsWaitingDownloads(t *testing.T) {
	d, _, lib := oneAlbum(t)
	server := serve(t, d, lib)
	for _, state := range []model.DownloadState{model.DownloadRunning, model.DownloadWaiting} {
		if _, err := repos.NewDownloads(d).Add(model.Download{Artist: "Bo", Title: "Quiet", State: state, Done: 1, Total: 4}); err != nil {
			t.Fatal(err)
		}
	}

	_, got := call(t, server, http.MethodGet, "/api/v1/jobs", tokenOf(t, server), "")
	want := []any{
		map[string]any{"id": 1.0, "running": true, "done": 1.0, "total": 4.0},
		map[string]any{"id": 2.0, "running": false, "done": 1.0, "total": 4.0},
	}
	if !reflect.DeepEqual(got["downloads"], want) {
		t.Errorf("downloads: %v, want %v", got["downloads"], want)
	}
}

// What an unserved queue holds is not going to run, so it is not told.
func TestAPIJobsUnserved(t *testing.T) {
	d, folders, lib := oneAlbum(t)
	server, in := serveInbox(t, d, lib, folders, nil)
	job := jobs.Job{Kind: "inbox.preview", Key: "auto/Fog", Run: func(context.Context) error { return nil }}
	if err := queues[in].Add(job); err != nil {
		t.Fatal(err)
	}

	_, got := call(t, server, http.MethodGet, "/api/v1/jobs", tokenOf(t, server), "")
	if !reflect.DeepEqual(got["jobs"], []any{}) {
		t.Errorf("jobs: %v, want none", got["jobs"])
	}
}
