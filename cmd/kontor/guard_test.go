package main

import (
	"errors"
	"io"
	"strconv"
	"testing"
	"time"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// A stored preview that gives one disc the value of its album is refused by a
// program that knows nothing of the run that would have written both (Z-04):
// wiring alone guards it, before any job is restored.
func TestApplyOneDisc(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "new album", ".flac", 1) // the folders of a program
	config(t, folders, false)
	for _, disc := range []string{"Ann/Fog/CD1", "Ann/Fog/CD2"} {
		testkit.Audio(t, folders[model.RootLibrary]+"/"+disc+"/1.flac",
			model.Tags{"ALBUM": {"Fog"}, "ALBUMARTIST": {"Ann"}, "DISCNUMBER": {disc[len(disc)-1:]}, "TRACKNUMBER": {"1"}})
	}

	a, err := open()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.db.Close() })
	if _, err := a.library.Scan(t.Context()); err != nil {
		t.Fatal(err)
	}
	found, err := scan.Here(folders, model.Place{Root: model.RootLibrary, Rel: "Ann/Fog/CD1"})
	if err != nil {
		t.Fatal(err)
	}
	track := found.Tracks[0]
	sum, err := scan.SumAt(folders, track.Place)
	if err != nil {
		t.Fatal(err)
	}
	wanted, err := plan.Edit("Fog", "Ann/Fog/CD1", []plan.Wish{{Track: track, Sum: sum, Tags: model.Tags{model.TagAlbumGain: {"-1.00 dB"}}}}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	stored, err := a.changes.Preview(wanted, model.OriginOwner)
	if err != nil {
		t.Fatal(err)
	}

	err = run(t.Context(), []string{"apply", strconv.FormatInt(stored.ID, 10)}, io.Discard)
	if !errors.Is(err, library.ErrSharedValue) {
		t.Errorf("one disc: %v", err)
	}
}
