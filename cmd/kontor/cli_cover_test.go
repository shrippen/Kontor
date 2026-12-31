package main

import (
	"strconv"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/testkit"
)

// show, and so preview, say what the archive answered for the cover (#265).
func TestShowArchiveCover(t *testing.T) {
	d := testkit.Database(t)
	a := &app{changes: change.New(repos.NewChanges(d), repos.NewMark(d), nil, testkit.Folders(t))}
	for answer, want := range map[model.ArchiveAnswer]string{
		model.ArchiveFound:   "cover from the Cover Art Archive",
		model.ArchiveNone:    "the Cover Art Archive has none",
		model.ArchiveFailed:  "gave no usable answer",
		model.ArchiveBlocked: "a broken file of the album has the name",
		"":                   "",
	} {
		id, err := repos.NewChanges(d).Add(model.Change{Library: model.MusicLibrary, Kind: model.ChangeImport, Report: &model.ImportReport{Archive: answer}})
		if err != nil {
			t.Fatal(err)
		}
		var out strings.Builder
		if err := a.onChange(&out, "show", strconv.FormatInt(id, 10)); err != nil {
			t.Fatal(err)
		}
		if got := out.String(); !strings.Contains(got, want) || want == "" && strings.Contains(got, "cover") {
			t.Errorf("%q: %q", answer, got)
		}
	}
}

// show, and so preview, say why the preview lacks genres (#425).
func TestShowNoGenres(t *testing.T) {
	d := testkit.Database(t)
	a := &app{changes: change.New(repos.NewChanges(d), repos.NewMark(d), nil, testkit.Folders(t))}
	id, err := repos.NewChanges(d).Add(model.Change{Library: model.MusicLibrary, Kind: model.ChangeImport,
		Report: &model.ImportReport{NoGenres: "last.fm album.gettoptags: too many requests"}})
	if err != nil {
		t.Fatal(err)
	}

	var out strings.Builder
	if err := a.onChange(&out, "show", strconv.FormatInt(id, 10)); err != nil {
		t.Fatal(err)
	}
	if want := "no genres from Last.fm: last.fm album.gettoptags: too many requests"; !strings.Contains(out.String(), want) {
		t.Errorf("%q missing: %q", want, out.String())
	}
}
