package change_test

import (
	"slices"
	"testing"

	"kontor/internal/model"
	"kontor/internal/services/change"
)

// The view tells a new tag from a removed and a changed one, in the order
// of the names, and joins several values with "; ".
func TestView(t *testing.T) {
	c := model.Change{Steps: []model.Step{{
		Kind:   model.StepCopy,
		From:   model.Place{Root: model.RootInbox, Rel: "auto/a/01.flac"},
		To:     model.Place{Root: model.RootLibrary, Rel: "A/01.flac"},
		Before: model.Tags{"ARTIST": {"Old"}, "GENRE": {"Rock"}, "MIX": {"a", "b"}, "MOOD": {"calm", "dark"}},
		After:  model.Tags{"ARTIST": {"New"}, "COMMENT": {"x", "y"}, "GENRE": {}, "MIX": {"a; b"}, "MOOD": {"calm", "dark"}},
	}}}

	got := change.View(c)
	if len(got) != 1 || got[0].Kind != model.StepCopy || got[0].From != "inbox:auto/a/01.flac" || got[0].To != "library:A/01.flac" {
		t.Fatalf("step %+v", got)
	}
	want := []change.TagView{
		{Name: "ARTIST", Was: "Old", Will: "New", Kind: change.TagChanged},
		{Name: "COMMENT", Was: "", Will: "x; y", Kind: change.TagNew, Values: 2},
		{Name: "GENRE", Was: "Rock", Will: "", Kind: change.TagRemoved, Values: 0},
		{Name: "MIX", Was: "a; b", Will: "a; b", Kind: change.TagChanged, Values: 1},
		{Name: "MOOD", Was: "calm; dark", Will: "calm; dark", Kind: change.TagChanged, Values: 2},
	}
	if !slices.Equal(got[0].Tags, want) {
		t.Errorf("tags %+v, want %+v", got[0].Tags, want)
	}
}

// A written file shows its target only.
func TestViewWrite(t *testing.T) {
	place := model.Place{Root: model.RootLibrary, Rel: "A/01.lrc"}
	got := change.View(model.Change{Steps: []model.Step{{Kind: model.StepWrite, From: place, To: place, Content: "x"}}})
	if len(got) != 1 || got[0].Kind != model.StepWrite || got[0].From != "" || got[0].To != "library:A/01.lrc" {
		t.Errorf("step %+v", got)
	}
}

// Only a step that drops pictures says so.
func TestViewImages(t *testing.T) {
	got := change.View(model.Change{Steps: []model.Step{{Kind: model.StepCopy, Images: model.ImagesDrop}, {Kind: model.StepCopy}}})
	if len(got) != 2 || !got[0].DropsImages || got[1].DropsImages {
		t.Errorf("steps %+v", got)
	}
}

// A cover written out of the tracks says their pictures stay, unless a
// copy of the change drops them; lyrics say nothing.
func TestViewCoverKept(t *testing.T) {
	cover := model.Step{Kind: model.StepWrite, To: model.Place{Root: model.RootLibrary, Rel: "A/cover.png"}}
	lyrics := model.Step{Kind: model.StepWrite, To: model.Place{Root: model.RootLibrary, Rel: "A/01.lrc"}}

	kept := change.View(model.Change{Steps: []model.Step{{Kind: model.StepCopy}, cover, lyrics}})
	if kept[0].KeepsImages || !kept[1].KeepsImages || kept[2].KeepsImages {
		t.Errorf("kept: %+v", kept)
	}
	dropped := change.View(model.Change{Steps: []model.Step{{Kind: model.StepCopy, Images: model.ImagesDrop}, cover}})
	if dropped[1].KeepsImages {
		t.Errorf("dropped: %+v", dropped)
	}
}

// A replacement shows the files that go to the trash, and names the album
// by the tags of its first copy, not of the moves before it.
func TestViewReplace(t *testing.T) {
	trashed := model.Step{Kind: model.StepMove, From: model.Place{Root: model.RootLibrary, Rel: "A/Old/1.flac"}, To: model.Place{Root: model.RootTrash, Rel: "x/1.flac"}}
	copied := model.Step{Kind: model.StepCopy, After: model.Tags{model.TagAlbum: {"Fog"}, model.TagAlbumArtist: {"Ann"}, model.TagReleaseID: {"rel"}}}
	c := model.Change{Title: "new", Replaces: "A/Old", Steps: []model.Step{trashed, copied}}

	got := change.View(c)
	if len(got) != 2 || !got[0].Trashes || got[1].Trashes {
		t.Errorf("steps %+v", got)
	}
	if album := change.Album(c); album != "Fog – Ann" {
		t.Errorf("album %q", album)
	}
	if ids := change.Wanted(c)[model.TagReleaseID]; !slices.Equal(ids, []string{"rel"}) {
		t.Errorf("release %v", ids)
	}
}

// A tag of a book that is written as it was, or removed though not seen, is
// no change to show.
func TestViewLeavesOutSame(t *testing.T) {
	step := model.Step{Kind: model.StepCopy, Before: model.Tags{"SERIES": {"Water"}, "PART": nil, "TITLE": {"old"}},
		After: model.Tags{"SERIES": {"Water"}, "PART": nil, "TITLE": {"Sea"}}}
	tags := change.View(model.Change{Library: "books", Kind: model.ChangeImport, Steps: []model.Step{step}})[0].Tags
	if len(tags) != 1 || tags[0].Name != "TITLE" {
		t.Errorf("%+v", tags)
	}
}
