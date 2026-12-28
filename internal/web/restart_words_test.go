package web_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// The writing of lyrics of many albums is done after a restart: the wiring tells
// the run how to do its albums, here the helper of the test. One given up is told.
func TestWordsRunOutlivesRestart(t *testing.T) {
	d, folders := testkit.Database(t), testkit.Folders(t)
	testkit.Audio(t, filepath.Join(folders[model.RootLibrary], "Ann/Sea/Tide.flac"), model.Tags{"ALBUM": {"Sea"}, "ALBUMARTIST": {"Ann"}, "TITLE": {"Tide"}})
	journal := repos.NewJobs(d)
	lib := library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t))
	care := albumCareOf(t, d, lib, folders)
	if _, err := lib.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}

	runs := jobs.New()
	runs.Keep("runs", journal)
	care.UseRuns(repos.NewChanges(d), runs)
	server, _ := serveInbox(t, d, lib, folders, nil)
	if _, err := journal.Add("runs", "library.many.run", "", []byte(`{"purpose":"words","run":1,"tasks":[{"folder":"QW5uL1NlYQ==","data":"eyJkbyI6InN1cmUiLCJzdGFtcCI6IngifQ=="}]}`)); err != nil {
		t.Fatal(err)
	}
	if err := runs.Restore(); err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { runs.Serve(ctx); close(done) }()
	t.Cleanup(func() { stop(); <-done })
	// Nothing sure is there, so the album is told as changed since.
	until(t, func() bool {
		return strings.Contains(page(t, server, "/durchgang"), "Geschrieben: 0 von 1 Alben.")
	})
	until(t, func() bool {
		rows, err := journal.List("runs")
		return err == nil && len(rows) == 0
	})
}
