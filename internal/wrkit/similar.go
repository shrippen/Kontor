package wrkit

import (
	"fmt"
	"strings"

	"go.senan.xyz/wrtag"
	"go.senan.xyz/wrtag/tags/normtag"

	"kontor/internal/model"
)

// albumFields are compared once per album, as wrtag's DiffRelease does.
var albumFields = []struct{ field, tag string }{
	{"release", normtag.Album},
	{"artist", normtag.AlbumArtist},
	{"label", normtag.Label},
	{"catalogue num", normtag.CatalogueNum},
	{"barcode", normtag.Barcode},
	{"media format", normtag.MediaFormat},
}

// Similarity scores a folder's tags, in playing order, against a release:
// 100 when they agree, less for each letter that differs, as wrtag
// computes it. A field empty on either side counts for nothing.
func Similarity(files []model.Tags, release model.Release) (float64, []model.Difference) {
	if len(files) == 0 || len(release.Tracks) == 0 {
		return 0, nil
	}

	var score float64
	differ := wrtag.Differ(&score)
	var out []model.Difference
	compare := func(field, have, want string) {
		d := differ(1, field, have, want)
		out = append(out, model.Difference{Field: field, Have: have, Want: want, Equal: d.Equal})
	}

	first := release.Tracks[0].Tags
	for _, f := range albumFields {
		compare(f.field, Get(files[0], f.tag), Get(first, f.tag))
	}

	// Track by track, "Artist – Title", e.g. "Ann – Harbour".
	for i := range max(len(files), len(release.Tracks)) {
		var have, want string
		if i < len(files) {
			have = artistTitle(files[i])
		}
		if i < len(release.Tracks) {
			want = artistTitle(release.Tracks[i].Tags)
		}
		compare(fmt.Sprintf("track %d", i+1), have, want)
	}
	return score, out
}

func artistTitle(tags model.Tags) string {
	var parts []string
	for _, value := range []string{Get(tags, normtag.Artist), Get(tags, normtag.Title)} {
		if value != "" {
			parts = append(parts, value)
		}
	}
	return strings.Join(parts, " – ")
}
