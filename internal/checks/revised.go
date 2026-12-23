package checks

import (
	"cmp"
	"slices"
	"strconv"

	"kontor/internal/model"
	"kontor/internal/wrkit"
)

// What is compared of an album and of each track (Z-03). Other tags are left
// out: they were often never written, or by the owner.
var (
	albumFacts = []string{model.TagAlbum, model.TagAlbumArtist, model.TagDate, model.TagReleaseCountry, model.TagLabel, tagCatalog, tagBarcode, model.TagReleaseID}
	trackFacts = []string{model.TagTitle, model.TagArtist}
)

const (
	tagCatalog        = "CATALOGNUMBER"
	tagBarcode        = "BARCODE"
	tagReleaseTrackID = "MUSICBRAINZ_RELEASETRACKID"
)

// spot is where a track stands on a release.
type spot struct{ disc, number int }

// Revised lists what a release says otherwise than the files of its album,
// the same change of several tracks once. A tag the files lack is no
// difference. Tracks are compared by their ID on the release, else by disc
// and number; one the release has no more is named, one the files lack is
// not: other checks tell. A file that cannot be read says nothing, nor does
// one without a number whose ID is not found.
func Revised(tracks []model.TrackRow, release model.Release) []model.Revision {
	tracks = slices.DeleteFunc(slices.Clone(tracks), func(t model.TrackRow) bool { return t.Problem != "" })
	if len(tracks) == 0 || len(release.Tracks) == 0 {
		return nil
	}
	var out []model.Revision
	note := func(where, tag, is, now string) {
		i := slices.IndexFunc(out, func(r model.Revision) bool {
			return where != "" && len(r.Tracks) > 0 && r.Tag == tag && r.Is == is && r.Now == now
		})
		if i < 0 {
			i = len(out)
			out = append(out, model.Revision{Tag: tag, Is: is, Now: now})
		}
		if where != "" {
			out[i].Tracks = append(out[i].Tracks, where)
		}
	}
	differ := func(where string, facts []string, have, want model.Tags) {
		for _, tag := range facts {
			if is, now := wrkit.Get(have, tag), wrkit.Get(want, tag); is != "" && now != "" && is != now {
				note(where, tag, is, now)
			}
		}
	}
	differ("", albumFacts, tracks[0].Tags, release.Tracks[0].Tags)

	byID, bySpot := map[string]model.Tags{}, map[spot]model.Tags{}
	for _, t := range release.Tracks {
		byID[wrkit.Get(t.Tags, tagReleaseTrackID)] = t.Tags
		bySpot[spotOf(t.Tags)] = t.Tags
	}
	for _, t := range tracks {
		at := spotOf(t.Tags)
		where := strconv.Itoa(at.disc) + "-" + strconv.Itoa(at.number)
		id := wrkit.Get(t.Tags, tagReleaseTrackID)
		want := byID[id]
		if id == "" || want == nil {
			want = bySpot[at]
		}
		if want == nil && at.number == 0 {
			continue
		}
		if want == nil {
			note(where, model.TagTitle, t.Title, "")
			continue
		}
		differ(where, trackFacts, t.Tags, want)
	}
	return out
}

// RevisedNamed is Revised for imports that write names this way: with
// English ones an album is right with its artists in either script.
func RevisedNamed(tracks []model.TrackRow, release model.Release, names model.ArtistNames) []model.Revision {
	found := Revised(tracks, release)
	if names != model.NamesEnglish {
		return found
	}
	if english := Revised(tracks, wrkit.EnglishArtists(release)); len(english) <= len(found) {
		return english
	}
	return found
}

func spotOf(tags model.Tags) spot {
	return spot{disc: cmp.Or(wrkit.Number(tags, model.TagDisc), 1), number: wrkit.Number(tags, model.TagTrack)}
}
