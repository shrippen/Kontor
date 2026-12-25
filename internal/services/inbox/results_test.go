package inbox

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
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
	history     = 100             // imports carried out, each with a cover
	waiting     = 10              // folders with an open preview
	coverBytes  = 1 << 20         // what each of them writes
	listBudget  = 3 * time.Second // not measured with the race detector
	listMemory  = 4 << 20         // far less than the covers of the previews
	imported    = model.StateApplied
	openPreview = model.StatePlanned
)

// stored adds an import of an inbox folder that writes a cover.
func stored(t *testing.T, changes *repos.Changes, folder string, state model.ChangeState) {
	t.Helper()
	cover := strings.Repeat("\x00", coverBytes)
	from := model.Place{Root: model.RootInbox, Rel: folder + "/1.flac"}
	to := model.Place{Root: model.RootLibrary, Rel: folder + "/cover.png"}
	_, err := changes.Add(model.Change{
		Kind: model.ChangeImport, Origin: model.OriginOwner, Title: folder, Folder: folder, State: state,
		Steps: []model.Step{
			{Kind: model.StepCopy, From: from, To: model.Place{Root: model.RootLibrary, Rel: folder + "/1.flac"}},
			{Kind: model.StepWrite, From: to, To: to, FromSum: model.ContentSum(cover), Content: cover},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
}

// The inbox page lists its folders without the bytes of the covers the
// history and the open previews hold: it stays as fast as without them.
func TestResultsLoadNoContent(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	folders := testkit.Folders(t)
	changes, matches := repos.NewChanges(d), repos.NewMatches(d)
	service := change.New(changes, repos.NewMark(d), apply.New(folders, apply.Writable), folders)
	s := New(folders, nil, nil, service, matches, repos.NewAlbums(d), Rules{}, jobs.New())
	served(t, s) // as in the server: folders may be asked for

	for i := range history {
		stored(t, changes, fmt.Sprintf("auto/done %d", i), imported)
	}
	for i := range waiting {
		folder := fmt.Sprintf("preview/open %d", i)
		stored(t, changes, folder, openPreview)
		if err := matches.Set(model.Found{Folder: folder, Files: 1}); err != nil {
			t.Fatal(err)
		}
	}

	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	start := time.Now()
	results, err := s.Results()
	took := time.Since(start)
	runtime.ReadMemStats(&after)
	if err != nil || len(results) != waiting {
		t.Fatalf("%d results, %v", len(results), err)
	}

	used := after.TotalAlloc - before.TotalAlloc
	t.Logf("Results took %v and allocated %d KB", took, used>>10)
	if !raced && took > listBudget {
		t.Errorf("took %v, more than %v", took, listBudget)
	}
	if used > listMemory {
		t.Errorf("allocated %d KB: the previews' content was loaded", used>>10)
	}

	planned, err := service.Planned("preview/open 0")
	if err != nil || len(planned.Steps) != 2 {
		t.Fatalf("planned: %+v %v", planned, err)
	}
	for _, step := range planned.Steps {
		if step.Content != "" {
			t.Errorf("Planned loads %d bytes of content", len(step.Content))
		}
	}
}
