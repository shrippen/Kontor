package wrkit

import (
	"encoding/json"
	"slices"
	"strings"
	"unicode"

	"go.senan.xyz/wrtag"
	"go.senan.xyz/wrtag/musicbrainz"

	"kontor/internal/model"
)

// Similarity scores a folder's tags, in playing order, against a release
// with wrtag's DiffRelease: 100 when they agree, less for each letter
// that differs. A field empty on either side counts for nothing; so does
// a release without the service's answer.
func Similarity(files []model.Tags, release model.Release) float64 {
	score, _, _ := compare(files, release)
	return score
}

// Stand says what an entry of the files is to the track at its place.
type Stand int

const (
	Placed   Stand = iota // the file of that track
	Absent                // stands in for a track the folder lacks
	Unplaced              // a file whose track is not known
)

// Differs names what lowers Similarity: the fields both sides fill otherwise.
// stands are those of the files, all Placed where none are given.
func Differs(files []model.Tags, release model.Release, stands ...Stand) (out model.Unlike) {
	_, diffs, tracks := compare(files, release)
	for _, d := range diffs {
		var had, offered strings.Builder
		for _, part := range d.Before {
			had.WriteString(part.Text)
		}
		for _, part := range d.After {
			offered.WriteString(part.Text)
		}
		if !differs(had.String(), offered.String()) {
			continue // counts for nothing in the score
		}

		switch d.Field {
		case "release":
			out.Album = true
		case "artist":
			out.Artist = true
		case "label":
			out.Label = true
		case "catalogue num":
			out.Catalog = true
		case "barcode":
			out.Barcode = true
		case "media format":
			out.Format = true
		}
	}

	compareTracks(&out, files, tracks, stands)
	return out
}

// compareTracks counts the files that differ from their track. wrtag compares
// one as "artist – title": which of both it is, is looked up here. A file
// without a known track differs where no track has what it says.
func compareTracks(out *model.Unlike, files []model.Tags, tracks []musicbrainz.Track, stands []Stand) {
	for i, file := range files {
		stand := Placed
		if i < len(stands) {
			stand = stands[i]
		}

		var among []musicbrainz.Track
		switch {
		case stand == Unplaced:
			among = tracks
		case stand == Placed && i < len(tracks):
			among = tracks[i : i+1]
		}
		compareTrack(out, file, among)
	}
}

// compareTrack counts one file against the tracks it may be.
func compareTrack(out *model.Unlike, file model.Tags, among []musicbrainz.Track) {
	var titles, artists []string
	for _, track := range among {
		titles = append(titles, track.Title)
		artists = append(artists, musicbrainz.ArtistsString(track.Artists))
	}

	title, artist := Get(file, "TITLE"), Get(file, "ARTIST")
	if otherThanAll(title, titles) {
		out.Tracks++
	}
	if otherThanAll(artist, artists) {
		out.TrackArtists++
	}
	if lacks(title, titles) || lacks(artist, artists) {
		out.Lacking++
	}
}

// otherThanAll says whether had differs from each of offered.
func otherThanAll(had string, offered []string) bool {
	return len(offered) > 0 && !slices.ContainsFunc(offered, func(one string) bool { return !differs(had, one) })
}

// differs says whether both sides are filled and otherwise, as wrtag counts it.
func differs(had, offered string) bool {
	a, b := bare(had), bare(offered)
	return a != "" && b != "" && a != b
}

// lacks says whether the files have nothing where the release has something.
func lacks(had string, offered []string) bool {
	return bare(had) == "" && slices.ContainsFunc(offered, func(one string) bool { return bare(one) != "" })
}

// bare is what of a value wrtag compares: letters and numbers, without case.
func bare(value string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, value)
}

// compare is wrtag's DiffRelease on what Similarity takes.
func compare(files []model.Tags, release model.Release) (float64, []wrtag.Diff, []musicbrainz.Track) {
	var rel musicbrainz.Release
	if len(files) == 0 || json.Unmarshal(release.Source, &rel) != nil || len(rel.Media) == 0 {
		return 0, nil, nil
	}

	var tracks []musicbrainz.Track
	for i := range rel.Media {
		audio := audioTracks(&rel.Media[i])
		tracks = append(tracks, audio...)
	}

	tagFiles := make([]map[string][]string, len(files))
	for i, tags := range files {
		tagFiles[i] = tags
	}
	score, diffs := wrtag.DiffRelease(nil, &rel, tracks, tagFiles)
	return score, diffs, tracks
}
