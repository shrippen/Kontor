package wrkit

import (
	"cmp"
	"encoding/json"
	"maps"
	"strings"

	"go.senan.xyz/wrtag/musicbrainz"

	"kontor/internal/model"
	"kontor/internal/settings"
)

// NamedArtists names the artists of a release as the rules say for the country
// of each: e.g. "久石譲" becomes "Joe Hisaishi", and "Česká filharmonie" of CZ
// "Czech Philharmonic" while "Berliner Philharmoniker" of DE stays. A legal
// name does not count. How the release itself credits them (ARTIST_CREDIT)
// stays, and so do people who only wrote or played: MusicBrainz sends no
// aliases for them. A release without the service's answer stays as it is.
//
// The rule is choose and nothing else.
func NamedArtists(release model.Release, rules settings.ArtistLanguage) model.Release {
	var rel musicbrainz.Release
	if !renameArtists(&rel, choose(release, &rel, rules)) {
		return release
	}
	return retagged(release, &rel)
}

// ArtistChoices is what the rules say of the credited artists of a release, by
// their MusicBrainz ID; none without the service's answer.
func ArtistChoices(release model.Release, rules settings.ArtistLanguage) map[string]model.ArtistChoice {
	var rel musicbrainz.Release
	return choose(release, &rel, rules)
}

// Unnamed are the names of the release, those of writers and players too, that
// the rules want in English and for which MusicBrainz has no other.
func Unnamed(release model.Release, rules settings.ArtistLanguage) []string {
	var rel musicbrainz.Release
	chosen := choose(release, &rel, rules)

	var out []string
	note := func(one model.ArtistChoice) {
		if one.Rule != model.NamesOriginal && one.Name == one.Named {
			out = append(out, one.Name)
		}
	}
	for _, one := range chosen {
		note(one)
	}
	eachRelated(&rel, func(artist *musicbrainz.Artist) {
		if _, credited := chosen[artist.ID]; !credited && artist.Name != "" {
			// Their country is not sent.
			note(model.ArtistChoice{Name: artist.Name, Named: artist.Name, Rule: ruleFor(rules, "")})
		}
	})
	return out
}

// OriginalArtists gives a release its artists' names as MusicBrainz leads
// with them again, after NamedArtists: an album may be tagged with those.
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

// choose reads the answer of a release into rel and picks a name for each of
// its credited artists, by ID.
//
//	original: as MusicBrainz leads
//	script:   the English one, if that name is in another script
//	en:       also for a Latin name, its English primary artist name
func choose(release model.Release, rel *musicbrainz.Release, rules settings.ArtistLanguage) map[string]model.ArtistChoice {
	out := map[string]model.ArtistChoice{}
	if json.Unmarshal(release.Source, rel) != nil {
		return out
	}
	countries := countriesOf(release.Source)
	collect := func(credits []musicbrainz.ArtistCredit) {
		for i, script := range musicbrainz.ArtistsEnNames(credits) {
			artist := credits[i].Artist
			country := countries[artist.ID]
			one := model.ArtistChoice{Name: artist.Name, Named: artist.Name, Country: country, Rule: ruleFor(rules, country)}
			if one.Rule != model.NamesOriginal {
				one.Named = script
			}
			if one.Rule == model.NamesEnglish && script == artist.Name {
				one.Named = cmp.Or(englishName(artist.Aliases), artist.Name)
			}
			// Credited twice, one may come without aliases.
			if had, ok := out[artist.ID]; !ok || had.Named == had.Name {
				out[artist.ID] = one
			}
		}
	}
	collect(rel.Artists)
	eachTrack(rel, func(track *musicbrainz.Track) { collect(track.Artists) })
	return out
}

// ruleFor is the rule of a country; rules that are not set keep the original.
func ruleFor(rules settings.ArtistLanguage, country string) model.ArtistNames {
	return cmp.Or(rules.For(country), model.NamesOriginal)
}

// The alias that names an artist in English, in MusicBrainz' words.
const (
	aliasArtistName = "Artist name"
	aliasLocale     = "en" // or "en_GB" and the like
)

// englishName is the primary English artist name among the aliases, or "".
// wrtag keeps every Latin name; those are looked up here.
func englishName(aliases []musicbrainz.Alias) string {
	for _, alias := range aliases {
		english := alias.Locale == aliasLocale || strings.HasPrefix(alias.Locale, aliasLocale+"_")
		if english && alias.Primary && !alias.Ended && alias.Type == aliasArtistName {
			return alias.Name
		}
	}
	return ""
}

// countriesOf reads the country of each credited artist, by ID; wrtag leaves
// it out. Only those with one are listed.
func countriesOf(source []byte) map[string]string {
	type credits []struct {
		Artist struct{ ID, Country string } `json:"artist"`
	}
	type track struct {
		Artists credits `json:"artist-credit"`
	}
	var rel struct {
		Artists credits `json:"artist-credit"`
		Media   []struct {
			Pregap *track  `json:"pregap"`
			Tracks []track `json:"tracks"`
		} `json:"media"`
	}
	out := map[string]string{}
	if json.Unmarshal(source, &rel) != nil {
		return out
	}

	all := []credits{rel.Artists}
	for _, media := range rel.Media {
		if media.Pregap != nil {
			all = append(all, media.Pregap.Artists)
		}
		for _, one := range media.Tracks {
			all = append(all, one.Artists)
		}
	}
	for _, list := range all {
		for _, credit := range list {
			if credit.Artist.Country != "" {
				out[credit.Artist.ID] = credit.Artist.Country
			}
		}
	}
	return out
}

// renameArtists puts the chosen names into a release, also where one of its
// artists wrote or played; false if none has another.
func renameArtists(rel *musicbrainz.Release, chosen map[string]model.ArtistChoice) bool {
	changed := false
	for _, one := range chosen {
		changed = changed || one.Named != one.Name
	}
	if !changed {
		return false
	}

	rename := func(artist *musicbrainz.Artist) {
		if one, ok := chosen[artist.ID]; ok && one.Named != one.Name {
			artist.Name = one.Named
		}
	}
	for i := range rel.Artists {
		rename(&rel.Artists[i].Artist)
	}
	eachTrack(rel, func(track *musicbrainz.Track) {
		for i := range track.Artists {
			rename(&track.Artists[i].Artist)
		}
	})
	eachRelated(rel, rename)
	return true
}

// eachRelated visits the artists who wrote or played a track.
func eachRelated(rel *musicbrainz.Release, visit func(*musicbrainz.Artist)) {
	eachTrack(rel, func(track *musicbrainz.Track) {
		for i := range track.Recording.Relations {
			visit(&track.Recording.Relations[i].Artist)
			work := track.Recording.Relations[i].Work.Relations
			for j := range work {
				visit(&work[j].Artist)
			}
		}
	})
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
