// Package wrkit is what Kontor borrows from wrtag's calculations, in
// Kontor's own types. Pure.
package wrkit

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"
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
	out.Source = data
	for _, track := range out.Tracks {
		setDate(track.Tags, model.TagDate, when.Release)
		setDate(track.Tags, model.TagOriginalDate, when.Group.First)
	}
	return out, nil
}

func setDate(tags model.Tags, name, date string) {
	if date != "" {
		tags[name] = []string{date}
	}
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

// dataTrack is MusicBrainz' title for the data part of an enhanced CD.
const dataTrack = "[data track]"

// mediaTracks proposes the tags of one disc.
func mediaTracks(rel *musicbrainz.Release, media *musicbrainz.Media) []model.ReleaseTrack {
	tracks, skipped := audioTracks(media)
	out := make([]model.ReleaseTrack, 0, len(tracks))
	for i := range tracks {
		out = append(out, model.ReleaseTrack{
			Length: time.Duration(tracks[i].Length) * time.Millisecond,
			Tags:   trackTags(rel, media, &tracks[i]),
		})
	}

	// wrtag's total counts what was left out: 4 for 2 songs, a video and
	// a data track. The album would look incomplete.
	if skipped > 0 {
		total := strconv.Itoa(media.TrackCount - skipped)
		for _, track := range out {
			track.Tags[model.TagTrackTotal] = []string{total}
		}
	}
	return out
}

// audioTracks are the tracks of one disc that can be files, with the
// number left out. Video discs are left out, and so are a video and a
// data track on an audio disc, as in wrtag's releaseTracks, which is not
// exported.
func audioTracks(media *musicbrainz.Media) ([]musicbrainz.Track, int) {
	if strings.Contains(media.Format, "DVD") || strings.Contains(media.Format, "Blu-ray") {
		return nil, 0
	}

	tracks := media.Tracks
	if media.Pregap != nil {
		tracks = append([]musicbrainz.Track{*media.Pregap}, tracks...)
	}

	out := make([]musicbrainz.Track, 0, len(tracks))
	for _, track := range tracks {
		if track.Recording.Video || track.Title == dataTrack {
			continue
		}
		out = append(out, track)
	}
	return out, len(tracks) - len(out)
}

// describing are the tags whose absence says something: without a comment it
// is the plain edition, and an old "remastered" must go.
var describing = []string{model.TagAlbumComment, "COMPILATION", model.TagDiscSubtitle}

// trackTags is wrtag's WriteRelease plus what Kontor needs on top.
func trackTags(rel *musicbrainz.Release, media *musicbrainz.Media, trk *musicbrainz.Track) model.Tags {
	tags := model.Tags{}
	wrtag.WriteRelease(tags, rel, musicbrainz.AnyLabelInfo(rel), musicbrainz.AnyGenres(rel), media, trk)

	if rel.Country != "" {
		tags[model.TagReleaseCountry] = []string{rel.Country}
	}

	// What the release does not say stays in the file.
	for name, values := range tags {
		if len(values) == 0 && !slices.Contains(describing, name) {
			delete(tags, name)
		}
	}
	return tags
}
