package wrkit

import (
	"encoding/json"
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

// Differs names what lowers Similarity: the fields both sides fill otherwise.
func Differs(files []model.Tags, release model.Release) (out model.Unlike) {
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

	compareTracks(&out, files, tracks)
	return out
}

// compareTracks counts the tracks that differ. wrtag compares one as
// "artist – title": which of both it is, is looked up here.
func compareTracks(out *model.Unlike, files []model.Tags, tracks []musicbrainz.Track) {
	for i := range min(len(files), len(tracks)) {
		title, artist := Get(files[i], "TITLE"), Get(files[i], "ARTIST")
		offered := musicbrainz.ArtistsString(tracks[i].Artists)
		if differs(title, tracks[i].Title) {
			out.Tracks++
		}
		if differs(artist, offered) {
			out.TrackArtists++
		}
		if lacks(title, tracks[i].Title) || lacks(artist, offered) {
			out.Lacking++
		}
	}
}

// differs says whether both sides are filled and otherwise, as wrtag counts it.
func differs(had, offered string) bool {
	a, b := bare(had), bare(offered)
	return a != "" && b != "" && a != b
}

// lacks says whether the files have nothing where the release has something.
func lacks(had, offered string) bool { return bare(had) == "" && bare(offered) != "" }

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
