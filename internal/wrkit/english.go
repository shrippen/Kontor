package wrkit

import (
	"encoding/json"
	"maps"

	"go.senan.xyz/wrtag/musicbrainz"

	"kontor/internal/model"
)

// EnglishArtists names the artists of a release in English where their name
// is in another script and MusicBrainz has an English alias, e.g. "久石譲"
// becomes "Joe Hisaishi". A legal name does not count. How the release itself
// credits them (ARTIST_CREDIT) stays, and so do people who only wrote or
// played: MusicBrainz sends no aliases for them. A release without the
// service's answer stays as it is.
func EnglishArtists(release model.Release) model.Release {
	var rel musicbrainz.Release
	if json.Unmarshal(release.Source, &rel) != nil || !renameArtists(&rel) {
		return release
	}
	return retagged(release, &rel)
}

// OriginalArtists gives a release its artists' names as MusicBrainz leads
// with them again, after EnglishArtists: an album may be tagged with those.
func OriginalArtists(release model.Release) model.Release {
	var rel musicbrainz.Release
	if json.Unmarshal(release.Source, &rel) != nil {
		return release
	}
	return retagged(release, &rel)
}

// retagged is release with the tags rel proposes, track by track.
func retagged(release model.Release, rel *musicbrainz.Release) model.Release {
	named, err := fromRelease(rel)
	if err != nil || len(named.Tracks) != len(release.Tracks) {
		return release
	}

	out := release
	out.Tracks = make([]model.ReleaseTrack, len(release.Tracks))
	for i, track := range release.Tracks {
		tags := maps.Clone(track.Tags) // some come from elsewhere, e.g. the links
		maps.Copy(tags, named.Tracks[i].Tags)
		out.Tracks[i] = model.ReleaseTrack{Length: track.Length, Tags: tags}
	}
	return out
}

// renameArtists puts the English names into a release, also where one of its
// artists wrote or played; false if none has another.
func renameArtists(rel *musicbrainz.Release) bool {
	english := map[string]string{} // by ID
	collect := func(credits []musicbrainz.ArtistCredit) {
		for i, name := range musicbrainz.ArtistsEnNames(credits) {
			if name != credits[i].Artist.Name {
				english[credits[i].Artist.ID] = name
			}
		}
	}
	collect(rel.Artists)
	eachTrack(rel, func(track *musicbrainz.Track) { collect(track.Artists) })
	if len(english) == 0 {
		return false
	}

	rename := func(artist *musicbrainz.Artist) {
		if name, ok := english[artist.ID]; ok {
			artist.Name = name
		}
	}
	credited := func(credits []musicbrainz.ArtistCredit) {
		for i := range credits {
			rename(&credits[i].Artist)
		}
	}
	related := func(relations []musicbrainz.Relation) {
		for i := range relations {
			rename(&relations[i].Artist)
			for j := range relations[i].Work.Relations {
				rename(&relations[i].Work.Relations[j].Artist)
			}
		}
	}
	credited(rel.Artists)
	eachTrack(rel, func(track *musicbrainz.Track) {
		credited(track.Artists)
		related(track.Recording.Relations)
	})
	return true
}

// eachTrack visits every track of a release, a hidden first one too.
func eachTrack(rel *musicbrainz.Release, visit func(*musicbrainz.Track)) {
	for i := range rel.Media {
		if rel.Media[i].Pregap != nil {
			visit(rel.Media[i].Pregap)
		}
		for j := range rel.Media[i].Tracks {
			visit(&rel.Media[i].Tracks[j])
		}
	}
}
