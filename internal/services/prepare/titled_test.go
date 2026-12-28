package prepare

import (
	"testing"

	"kontor/internal/model"
	"kontor/internal/plan"
)

// Without an album title an import is called by its folder, as before.
func TestTitled(t *testing.T) {
	for want, tags := range map[string]model.Tags{
		"Fog – Ann; Bo": {model.TagAlbum: {"Fog"}, model.TagAlbumArtist: {"Ann", "Bo"}},
		"Fog":           {model.TagAlbum: {"Fog"}},
		"ann_fog":       {model.TagAlbumArtist: {"Ann"}},
	} {
		if got := titled("preview/ann_fog", []plan.Wish{{Tags: tags}}); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}
