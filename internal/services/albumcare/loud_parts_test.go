package albumcare_test

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"go.senan.xyz/taglib"

	"kontor/internal/drivers/ffmpeg"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/services/albumcare"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
)

// An album that is all there is gets its value, whatever its tags leave out
// and its name sounds like.
func TestLoudnessAllThere(t *testing.T) {
	for name, c := range map[string]struct {
		folder string
		tags   model.Tags
	}{
		"one disc of one, no number": {"Ann/Fog", model.Tags{"ALBUM": {"Fog"}, "DISCTOTAL": {"1"}}},
		"a name like a disc":         {"Ann/Bonus Beats", model.Tags{"ALBUM": {"Bonus Beats"}, "DISCNUMBER": {"1"}, "DISCTOTAL": {"1"}}},
		"a name like a disc, bare":   {"Ann/Bonus Beats", model.Tags{"ALBUM": {"Bonus Beats"}}},
	} {
		t.Run(name, func(t *testing.T) {
			w := loudWorld(t, deaf{}, 2, func(w world) {
				w.made(t, c.folder+"/1.flac", loudTone, c.tags)
				w.made(t, "Ann/Sea/1.flac", quietTone, model.Tags{"ALBUM": {"Sea"}})
			})
			if run := w.measured(t, c.folder); len(run.Albums) != 1 || run.Albums[0].Only != "" {
				t.Errorf("%+v", run.Albums)
			}
		})
	}
}

// One disc is not written alone from its own preview: all or none.
func TestLoudnessOneDiscAlone(t *testing.T) {
	w := twoDiscs(t)
	run := w.measured(t, "Ann/Fog/CD1")

	err := w.library.AskWrite("Ann/Fog/CD1", run.Albums[0].Change)
	if !errors.Is(err, library.ErrSharedValue) {
		t.Fatalf("one disc: %v", err)
	}
	if run = w.loudWritten(t); run.Count(albumcare.LoudWritten) != 2 {
		t.Errorf("then all: %+v", run.Albums)
	}
}

// Nor by whoever else has the stored preview applied, as "kontor apply" or
// the page after a restart, when the run that knows the discs is gone.
func TestLoudnessOneDiscStored(t *testing.T) {
	w := twoDiscs(t)
	run := w.measured(t, "Ann/Fog/CD1")

	err := w.changes.Apply(run.Albums[0].Change)
	if !errors.Is(err, library.ErrSharedValue) {
		t.Fatalf("one disc: %v", err)
	}
	if got := w.tagsAt(t, disc1); got[albumGain] != nil {
		t.Errorf("written: %v", got[albumGain])
	}
}

// The page refuses it at once, also when the last run is of another album.
func TestLoudnessOneDiscForgotten(t *testing.T) {
	w := loudWorld(t, deaf{}, 3, func(w world) {
		w.made(t, disc1, loudTone, discTags("1"))
		w.made(t, disc2, quietTone, discTags("2"))
		w.made(t, "Ann/Sea/1.flac", quietTone, model.Tags{"ALBUM": {"Sea"}})
	})
	preview := w.measured(t, "Ann/Fog/CD1").Albums[0].Change
	w.measured(t, "Ann/Sea")

	if err := w.library.AskWrite("Ann/Fog/CD1", preview); !errors.Is(err, library.ErrSharedValue) {
		t.Fatalf("one disc: %v", err)
	}
}

// Two albums in folders named like discs share no value.
func TestLoudnessOtherAlbumBeside(t *testing.T) {
	w := loudWorld(t, deaf{}, 2, func(w world) {
		w.made(t, disc1, loudTone, discTags("1"))
		w.made(t, disc2, quietTone, model.Tags{"ALBUM": {"Sea"}, "ALBUMARTIST": {"Bob"}})
	})
	sum, err := scan.Sum(w.path(disc2))
	if err != nil {
		t.Fatal(err)
	}
	wish := plan.Wish{Track: model.Track{Place: model.Place{Root: model.RootLibrary, Rel: disc2}}, Sum: sum, Tags: model.Tags{albumGain: {"2.00 dB"}}}
	planned, err := plan.Edit("Sea", "Ann/Fog/CD2", []plan.Wish{wish}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if planned, err = w.changes.Preview(planned, model.OriginOwner); err != nil {
		t.Fatal(err)
	}
	if err := w.changes.Apply(planned.ID); err != nil {
		t.Errorf("by hand: %v", err)
	}
}

// An album of one folder has no disc to wait for.
func TestLoudnessStoredAlone(t *testing.T) {
	w := loudWorld(t, deaf{}, 1, func(w world) {
		w.made(t, "Ann/Sea/1.flac", quietTone, model.Tags{"ALBUM": {"Sea"}})
	})
	run := w.measured(t, "Ann/Sea")

	if err := w.changes.Apply(run.Albums[0].Change); err != nil {
		t.Fatal(err)
	}
}

// A run is taken back for all discs of an album or for none.
func TestLoudnessDiscsBack(t *testing.T) {
	w := twoDiscs(t)
	w.measured(t, "Ann/Fog/CD1")
	w.loudWritten(t)
	if err := taglib.WriteTags(w.path(disc2), model.Tags{"COMMENT": {"since the run"}}, 0); err != nil {
		t.Fatal(err)
	}

	w.takenBack(t)

	one, two := w.tagsAt(t, disc1), w.tagsAt(t, disc2)
	if len(one[albumGain]) != 1 || len(two[albumGain]) != 1 {
		t.Errorf("half taken back: %v and %v", one[albumGain], two[albumGain])
	}
	var told []string
	for _, skip := range w.library.Many().Skipped {
		told = append(told, skip.Folder+" "+string(skip.Why)+" "+skip.Other)
	}
	slices.Sort(told)
	if got := strings.Join(told, "|"); got != "Ann/Fog/CD1 disc Ann/Fog/CD2|Ann/Fog/CD2 changed " {
		t.Errorf("told %q", got)
	}
}

// vanishing is a meter after whose look at a file it is gone.
type vanishing struct {
	albumcare.Meter
	gone string
}

func (v vanishing) Measure(ctx context.Context, file string) (model.Loudness, error) {
	out, err := v.Meter.Measure(ctx, file)
	if strings.HasSuffix(file, v.gone) {
		return out, errors.Join(err, os.Remove(file))
	}
	return out, err
}

// A disc that cannot be planned leaves no preview of the other with the value
// of the album.
func TestLoudnessNoStalePreview(t *testing.T) {
	w := twoDiscs(t)
	w.measured(t, "Ann/Fog/CD1")
	w.loudWritten(t)
	if err := taglib.WriteTags(w.path(disc1), model.Tags{albumGain: nil}, 0); err != nil {
		t.Fatal(err)
	}
	w.scan(t, library.Result{Albums: 2, Read: 1})
	meter, err := ffmpeg.New(ffmpeg.Program)
	if err != nil {
		t.Fatal(err)
	}
	queue := jobs.New()
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { queue.Serve(ctx); close(done) }()
	t.Cleanup(func() { stop(); <-done })
	w.library.UseMeter(vanishing{Meter: meter, gone: disc2}, -18, plan.TagRules{}, queue)

	w.measured(t, "Ann/Fog/CD1")

	edit, err := w.library.Editing("Ann/Fog/CD1")
	if err != nil || edit.Planned != 0 {
		t.Errorf("a preview is left: %+v, %v", edit, err)
	}
}
