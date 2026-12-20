// Package wrkit is what Kontor borrows from wrtag's calculations, in
// Kontor's own types. Pure.
package wrkit

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"go.senan.xyz/wrtag"
	"go.senan.xyz/wrtag/musicbrainz"
	"go.senan.xyz/wrtag/tags/normtag"

	"kontor/internal/model"
)

// ErrNoTracks means the release has nothing Kontor could file.
var ErrNoTracks = errors.New("release has no audio tracks")

// NormKey maps the many spellings of a tag to one, e.g. "YEAR" to "DATE".
func NormKey(name string) string { return normtag.NormKey(name) }

// Get returns the first value of a tag, whatever its spelling.
func Get(tags model.Tags, name string) string { return normtag.Get(tags, name) }

// Values returns all values of a tag, whatever its spelling.
func Values(tags model.Tags, name string) []string { return normtag.Values(tags, name) }

// dates are the release's dates as MusicBrainz wrote them. wrtag reads
// "2003" as the first of January, which nobody claimed.
type dates struct {
	Release string `json:"date"`
	Group   struct {
		First string `json:"first-release-date"`
	} `json:"release-group"`
}

// ParseRelease turns MusicBrainz' answer into a proposal for tags.
func ParseRelease(data []byte) (model.Release, error) {
	var rel musicbrainz.Release
	if err := json.Unmarshal(data, &rel); err != nil {
		return model.Release{}, err
	}
	var when dates
	if err := json.Unmarshal(data, &when); err != nil {
		return model.Release{}, err
	}

	out, err := fromRelease(&rel)
	if err != nil {
		return model.Release{}, err
	}
	for _, track := range out.Tracks {
		track.Tags[model.TagDate] = oneOrNone(when.Release)
		track.Tags[model.TagOriginalDate] = oneOrNone(when.Group.First)
	}
	return out, nil
}

// oneOrNone is the tag for a value; without one the tag goes.
func oneOrNone(value string) []string {
	if value == "" {
		return nil
	}
	return []string{value}
}

func fromRelease(rel *musicbrainz.Release) (model.Release, error) {
	// wrtag reads Media[0] without a check.
	if len(rel.Media) == 0 {
		return model.Release{}, ErrNoTracks
	}

	out := model.Release{ID: rel.ID}
	for i := range rel.Media {
		out.Tracks = append(out.Tracks, mediaTracks(rel, &rel.Media[i])...)
	}
	if len(out.Tracks) == 0 {
		return model.Release{}, ErrNoTracks
	}
	return out, nil
}

// mediaTracks proposes the tags of one disc. Video discs are left out.
func mediaTracks(rel *musicbrainz.Release, media *musicbrainz.Media) []model.ReleaseTrack {
	if strings.Contains(media.Format, "DVD") || strings.Contains(media.Format, "Blu-ray") {
		return nil
	}

	tracks := media.Tracks
	if media.Pregap != nil {
		tracks = append([]musicbrainz.Track{*media.Pregap}, tracks...)
	}

	out := make([]model.ReleaseTrack, 0, len(tracks))
	for i := range tracks {
		out = append(out, model.ReleaseTrack{
			Length: time.Duration(tracks[i].Length) * time.Millisecond,
			Tags:   trackTags(rel, media, &tracks[i]),
		})
	}
	return out
}

// trackTags is wrtag's WriteRelease plus what Kontor needs on top. Tags the
// release has no value for come back empty, which means "remove".
func trackTags(rel *musicbrainz.Release, media *musicbrainz.Media, trk *musicbrainz.Track) model.Tags {
	tags := model.Tags{}
	wrtag.WriteRelease(tags, rel, musicbrainz.AnyLabelInfo(rel), musicbrainz.AnyGenres(rel), media, trk)

	tags[model.TagReleaseCountry] = oneOrNone(rel.Country)

	// MusicBrainz often has no genres: keep the ones the file has.
	for _, name := range []string{model.TagGenre, model.TagGenres} {
		if len(tags[name]) == 0 {
			delete(tags, name)
		}
	}
	return tags
}
