package web

import (
	"testing"

	"kontor/internal/model"
	"kontor/internal/services/change"
)

// The history and the origin of an album fold the same tags: those only programs
// read.
func TestTechnicalTags(t *testing.T) {
	names := []string{"MUSICBRAINZ_ALBUMID", "ACOUSTID_ID", "BARCODE", "ARTISTSORT", "ALBUMARTISTS", "ARTIST_CREDIT",
		model.TagTrackGain, model.TagAlbumPeak, model.TagTrackGainR128}
	for _, name := range names {
		told := digestOf(model.Change{Kind: model.ChangeImport},
			[]change.StepView{{Tags: []change.TagView{{Name: name, Will: "x", Kind: change.TagNew}}}})
		if len(told.Tech) != 1 {
			t.Errorf("history shows %s", name)
		}

		rows := bySource(&model.ImportReport{Fields: []model.FieldOrigin{
			{Name: name, From: []model.FieldFrom{{Source: model.SrcMusicBrainz}}}}})
		if len(rows) != 1 || len(rows[0].Technical) != 1 {
			t.Errorf("origin shows %s", name)
		}
	}
}

// "deluxe edition" is for people, though its name is one of MusicBrainz.
func TestCommentStaysOpen(t *testing.T) {
	if technical(model.TagAlbumComment) {
		t.Error("folded")
	}
}
