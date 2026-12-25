package inbox

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"kontor/internal/db"
	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
	"kontor/internal/testkit"
)

const (
	fullInbox = 1000
	// waitingBudget is far above what one look takes, and far below a look per folder.
	waitingBudget = 200 * time.Millisecond
)

// Counting a full inbox for the menu reads its previews at once, not one by one.
func TestWaitingQuick(t *testing.T) {
	tracks := 14 // of each album: a step into the library and one out of the inbox
	if raced {
		tracks = 2 // only the counts are checked then
	}

	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	folders := testkit.Folders(t)
	changes, matches := repos.NewChanges(d), repos.NewMatches(d)
	service := change.New(changes, repos.NewMark(d), apply.New(folders, apply.Writable), folders)
	s := New(folders, nil, nil, service, matches, repos.NewAlbums(d), Rules{}, jobs.New())
	served(t, s)
	if err := (change.Libraries{model.MusicLibrary: service}).Adopt(model.MusicLibrary); err != nil {
		t.Fatal(err)
	}

	for i := range fullInbox {
		folder := fmt.Sprintf("preview/open %d", i)
		var steps []model.Step
		for n := range tracks {
			from := model.Place{Root: model.RootInbox, Rel: fmt.Sprintf("%s/%02d.flac", folder, n)}
			steps = append(steps, model.Step{Kind: model.StepCopy, From: from, To: model.Place{Root: model.RootLibrary, Rel: folder + "/x.flac"}},
				model.Step{Kind: model.StepMove, From: from, To: model.Place{Root: model.RootTrash, Rel: from.Rel}})
		}
		if _, err := changes.Add(model.Change{Kind: model.ChangeImport, Origin: model.OriginOwner, State: openPreview,
			Title: folder, Folder: folder, Created: time.Now(), Steps: steps}); err != nil {
			t.Fatal(err)
		}
		if err := matches.Set(model.Found{Folder: folder, Files: tracks, Tries: 1, Searched: time.Now().Add(-time.Hour)}); err != nil {
			t.Fatal(err)
		}
	}

	s.recheck() // nothing is ready before the library was looked at

	start := time.Now()
	got, err := s.Waiting()
	took := time.Since(start)
	if err != nil || got.All != fullInbox || got.Ready != fullInbox {
		t.Fatalf("%+v %v", got, err)
	}
	if !raced && took > waitingBudget {
		t.Errorf("took %v, more than %v", took, waitingBudget)
	}
}
