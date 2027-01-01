package inbox

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
	"kontor/internal/services/prepare"
	"kontor/internal/testkit"
)

const (
	fullInbox = 1000
	// timings is how often each way is timed; the fastest counts, so that
	// what else the machine does decides nothing.
	timings = 3
)

// Counting a full inbox for the menu reads its previews at once, not one by one.
func TestWaitingQuick(t *testing.T) {
	tracks := 14 // of each album: a step into the library and one out of the inbox
	if raced {
		tracks = 2 // only the counts are checked then
	}

	d := testkit.Database(t)
	folders := testkit.Folders(t)
	changes, matches := repos.NewChanges(d), repos.NewMatches(d)
	service := change.New(changes, repos.NewMark(d), apply.New(folders, apply.Writable), folders)
	s := newService(folders, nil, nil, service, matches, repos.NewAlbums(d), prepare.Rules{}, jobs.New())
	served(t, s)
	if err := (change.Libraries{model.MusicLibrary: service}).Adopt(model.MusicLibrary); err != nil {
		t.Fatal(err)
	}

	folderNames := make([]string, fullInbox)
	for i := range fullInbox {
		folder := fmt.Sprintf("preview/open %d", i)
		folderNames[i] = folder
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

	got, err := s.Waiting()
	if err != nil || got.All != fullInbox || got.Ready != fullInbox {
		t.Fatalf("%+v %v", got, err)
	}
	if raced {
		return
	}

	// How long a look takes depends on the machine, so it is held against what
	// it must not be: a read of the previews folder by folder, timed in turn.
	var atOnce, oneByOne []time.Duration
	for range timings {
		atOnce = append(atOnce, timed(func() { _, err = s.Waiting() }))
		if err != nil {
			t.Fatal(err)
		}
		oneByOne = append(oneByOne, timed(func() {
			for _, folder := range folderNames {
				if _, _, err := changes.Previews([]string{folder}); err != nil {
					t.Fatal(err)
				}
			}
		}))
	}
	// A look at once takes about half as long; one by one takes at least as long.
	if took, slow := slices.Min(atOnce), slices.Min(oneByOne); took > slow*3/4 {
		t.Errorf("took %v, as long as folder by folder: %v", took, slow)
	}
}

// timed is how long do takes.
func timed(do func()) time.Duration {
	start := time.Now()
	do()
	return time.Since(start)
}
