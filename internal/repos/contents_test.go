package repos_test

import (
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/testkit"
)

// coverFrom is a planned change that takes an inbox file into a folder and
// writes a cover there.
func coverFrom(kind model.ChangeKind, origin model.ChangeOrigin, source, folder string) model.Change {
	track := model.Place{Root: model.RootLibrary, Rel: folder + "/1.flac"}
	cover := model.Place{Root: model.RootLibrary, Rel: folder + "/cover.jpg"}
	return model.Change{Kind: kind, Origin: origin, Title: "Fog", Folder: folder, State: model.StatePlanned, Steps: []model.Step{
		{Kind: model.StepCopy, From: model.Place{Root: model.RootInbox, Rel: source + "/1.flac"}, To: track},
		{Kind: model.StepWrite, From: cover, To: cover, FromSum: model.ContentSum("picture"), Content: "picture"},
	}}
}

// holds says whether the log still has the cover of a change.
func holds(t *testing.T, log *repos.Changes, id int64) bool {
	t.Helper()
	change, err := log.Full(id)
	if err != nil {
		t.Fatal(err)
	}
	return change.Steps[1].Content != ""
}

// What a change writes is kept until it is over: a repair may write it again.
func TestContentsGoAtEnd(t *testing.T) {
	for state, kept := range map[model.ChangeState]bool{
		model.StatePlanned: true, model.StateRunning: true, model.StateReverting: true, model.StateStuck: true,
		model.StateApplied: false, model.StateFailed: false, model.StateUndone: false,
	} {
		log := repos.NewChanges(testkit.Database(t))
		id, err := log.Add(coverFrom(model.ChangeImport, model.OriginOwner, "auto/Fog", "Ann/Fog"))
		if err != nil {
			t.Fatal(err)
		}
		if err := log.SetState(id, state, ""); err != nil {
			t.Fatal(err)
		}
		if got := holds(t, log, id); got != kept {
			t.Errorf("%s: kept %v, want %v", state, got, kept)
		}
	}
}

// A newer preview of the owner takes the place of the older one of the same
// inbox folder, or of the same album for pictures.
func TestContentsGoWhenSuperseded(t *testing.T) {
	const owner, auto = model.OriginOwner, model.OriginAuto
	first := coverFrom(model.ChangeImport, owner, "auto/Fog", "Ann/Fog")
	picture := coverFrom(model.ChangePicture, owner, "auto/Fog", "Ann/Fog")
	picture.Steps[0].From.Root = model.RootTrash

	for name, c := range map[string]struct {
		first, second model.Change
		library       string // of the second
		kept          bool
	}{
		"same folder":             {first: first, second: first},
		"other release":           {first: first, second: coverFrom(model.ChangeImport, owner, "auto/Fog", "Ann/[2001] Fog")},
		"copy of the album":       {first: first, second: coverFrom(model.ChangeImport, owner, "preview/Fog", "Ann/Fog"), kept: true},
		"Kontor's own try":        {first: first, second: coverFrom(model.ChangeImport, auto, "auto/Fog", "Ann/Fog"), kept: true},
		"other library":           {first: first, second: first, library: "novels", kept: true},
		"picture":                 {first: picture, second: picture},
		"picture of other album":  {first: picture, second: coverFrom(model.ChangePicture, owner, "auto/Fog", "Ann/Sea"), kept: true},
		"picture after an import": {first: first, second: picture, kept: true},
	} {
		log := repos.NewChanges(testkit.Database(t))
		old, err := log.Add(c.first)
		if err != nil {
			t.Fatal(name, err)
		}
		newer, err := log.Of(c.library).Add(c.second)
		if err != nil {
			t.Fatal(name, err)
		}
		if got := holds(t, log, old); got != c.kept {
			t.Errorf("%s: kept %v, want %v", name, got, c.kept)
		}
		if !holds(t, log, newer) {
			t.Errorf("%s: the new preview lost its cover", name)
		}
	}
}

// A change at work keeps its cover whatever is previewed meanwhile.
func TestContentsStayAtWork(t *testing.T) {
	log := repos.NewChanges(testkit.Database(t))
	change := coverFrom(model.ChangeImport, model.OriginOwner, "auto/Fog", "Ann/Fog")
	id, err := log.Add(change)
	if err != nil {
		t.Fatal(err)
	}
	if err := log.SetState(id, model.StateRunning, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := log.Add(change); err != nil {
		t.Fatal(err)
	}
	if !holds(t, log, id) {
		t.Error("a running change lost its cover")
	}
}

// Storing a preview stays quick with a long history: it holds up all other
// writing. It took half a second when it read all steps from the inbox.
func TestSpeedSupersede(t *testing.T) {
	const allowed = 100 * time.Millisecond

	d := testkit.Database(t)
	for _, query := range []string{
		`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 10000)
			INSERT INTO changes (id, kind, title, folder, state, origin, created) SELECT i, 'import', 'T', 'A', 'applied', 'owner', i FROM n`,
		`WITH RECURSIVE n(i) AS (SELECT 0 UNION ALL SELECT i + 1 FROM n WHERE i < 23)
			INSERT INTO steps (change_id, seq, kind, from_root, from_rel, to_root, to_rel, from_sum, before, after)
			SELECT c.id, i, 'copy', 'inbox', 'auto/' || c.id || '/' || i, 'library', 'A', 's', '{}', '{}' FROM changes c, n`,
	} {
		if _, err := d.Exec(query); err != nil {
			t.Fatal(err)
		}
	}

	log, best := repos.NewChanges(d), time.Hour
	for range 5 {
		start := time.Now()
		if _, err := log.Add(coverFrom(model.ChangeImport, model.OriginOwner, "auto/Fog", "Ann/Fog")); err != nil {
			t.Fatal(err)
		}
		best = min(best, time.Since(start))
	}
	if !raced && best > allowed {
		t.Errorf("stored after %v", best)
	}
}
