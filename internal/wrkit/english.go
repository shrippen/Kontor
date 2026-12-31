package wrkit

import (
	"cmp"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"go.senan.xyz/wrtag/musicbrainz"

	"kontor/internal/model"
	"kontor/internal/settings"
)

// NamedArtists names the artists of a release as the rules say for the country
// of each: e.g. "久石譲" becomes "Joe Hisaishi", and "Česká filharmonie" of CZ
// "Czech Philharmonic" while "Berliner Philharmoniker" of DE stays. A legal
// name does not count. How the release itself credits them (ARTIST_CREDIT)
// stays. People who only wrote or played keep theirs: MusicBrainz sends their
// country, but no aliases. A release without the service's answer stays as it is.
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
	countries := countriesOf(release.Source)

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
			note(model.ArtistChoice{Name: artist.Name, Named: artist.Name, Rule: ruleFor(rules, countries[artist.ID])})
		}
	})
	return out
}

// AlbumArtistNames are the ways some rule writes the album artist of a
// release: each of its artists as MusicBrainz leads or in English, e.g.
// "久石譲 & Czech Philharmonic". The library may have an album under any.
func AlbumArtistNames(release model.Release) []string {
	var out []string
	for _, one := range albumSpellings(release) {
		out = append(out, one.name)
	}
	return out
}

// NamedAsThere is release with its album artist written as in written, if some
// rule writes it so, e.g. an album taken in under earlier rules. Other artists
// keep the names the release has, but where written is the original throughout:
// then theirs are too.
func NamedAsThere(release model.Release, written string, rules settings.ArtistLanguage) model.Release {
	if len(release.Tracks) == 0 || TitleKey(Get(release.Tracks[0].Tags, model.TagAlbumArtist)) == TitleKey(written) {
		return release
	}
	for i, one := range albumSpellings(release) {
		if TitleKey(one.name) != TitleKey(written) {
			continue
		}
		var rel musicbrainz.Release
		chosen := choose(release, &rel, rules) // rel has the original names
		if i > 0 {                             // the first is the original throughout
			for id, named := range one.byID {
				choice := chosen[id]
				choice.Named = named
				chosen[id] = choice
			}
			renameArtists(&rel, chosen)
		}
		return retagged(release, &rel)
	}
	return release
}

// albumSpelling is the album artist written one way, and the name each of its
// artists has in it, by ID.
type albumSpelling struct {
	name string
	byID map[string]string
}

// maxSpellings bounds the ways of a long credit: each artist doubles them.
const maxSpellings = 64

// albumSpellings are all of them, the one MusicBrainz leads with first; none
// without the service's answer.
func albumSpellings(release model.Release) []albumSpelling {
	var rel musicbrainz.Release
	var uniform []map[string]model.ArtistChoice
	for _, names := range []model.ArtistNames{model.NamesOriginal, model.NamesScript, model.NamesEnglish} {
		uniform = append(uniform, choose(release, &rel, settings.ArtistLanguage{Default: names, Unknown: names}))
	}
	if len(uniform[0]) == 0 {
		return nil
	}

	out := []albumSpelling{{byID: map[string]string{}}}
	for _, credit := range rel.Artists {
		id := credit.Artist.ID
		var variants []string
		for _, chosen := range uniform {
			if named := chosen[id].Named; !slices.Contains(variants, named) {
				variants = append(variants, named)
			}
		}
		if len(out)*len(variants) > maxSpellings {
			variants = variants[:1]
		}

		var next []albumSpelling
		for _, one := range out {
			for _, named := range variants {
				byID := maps.Clone(one.byID)
				byID[id] = named
				next = append(next, albumSpelling{name: one.name + named + credit.JoinPhrase, byID: byID})
			}
		}
		out = next
	}
	return out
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
	if json.Unmarshal(release.Source, rel) != nil {
		return map[string]model.ArtistChoice{}
	}
	return pick(rel, countriesOf(release.Source), rules)
}

// pick is choose for an answer that is read already.
func pick(rel *musicbrainz.Release, countries map[string]string, rules settings.ArtistLanguage) map[string]model.ArtistChoice {
	out := map[string]model.ArtistChoice{}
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

// ArtistNamings are the credited artists of a release that some rule writes
// otherwise than MusicBrainz leads; none without the service's answer. It reads
// the answer once, so that any rules can be applied later (NamedBy).
func ArtistNamings(release model.Release) []model.ArtistNaming {
	var rel musicbrainz.Release
	if json.Unmarshal(release.Source, &rel) != nil {
		return nil
	}
	countries := countriesOf(release.Source)
	every := func(names model.ArtistNames) map[string]model.ArtistChoice {
		return pick(&rel, countries, settings.ArtistLanguage{Default: names, Unknown: names})
	}

	var out []model.ArtistNaming
	english := every(model.NamesEnglish)
	for id, script := range every(model.NamesScript) {
		one := model.ArtistNaming{ID: id, Name: script.Name, Country: script.Country, Script: script.Named, English: english[id].Named}
		if one.Script != one.Name || one.English != one.Name {
			out = append(out, one)
		}
	}
	return out
}

// NamedBy is what choose says of an artist under these rules.
func NamedBy(one model.ArtistNaming, rules settings.ArtistLanguage) model.ArtistChoice {
	out := model.ArtistChoice{Name: one.Name, Named: one.Name, Country: one.Country, Rule: ruleFor(rules, one.Country)}
	switch out.Rule {
	case model.NamesScript:
		out.Named = one.Script
	case model.NamesEnglish:
		out.Named = one.English
	}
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

// countriesOf reads the country of each artist, credited or related, by ID;
// wrtag leaves it out. Only those with one are listed.
func countriesOf(source []byte) map[string]string {
	type artist struct{ ID, Country string }
	type credits []struct {
		Artist artist `json:"artist"`
	}
	type relations []struct {
		Artist artist `json:"artist"`
		Work   struct {
			Relations []struct {
				Artist artist `json:"artist"`
			} `json:"relations"`
		} `json:"work"`
	}
	type track struct {
		Artists   credits `json:"artist-credit"`
		Recording struct {
			Relations relations `json:"relations"`
		} `json:"recording"`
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

	note := func(one artist) {
		if one.Country != "" {
			out[one.ID] = one.Country
		}
	}
	credited := func(list credits) {
		for _, credit := range list {
			note(credit.Artist)
		}
	}
	visit := func(one track) {
		credited(one.Artists)
		for _, relation := range one.Recording.Relations {
			note(relation.Artist)
			for _, work := range relation.Work.Relations {
				note(work.Artist)
			}
		}
	}

	credited(rel.Artists)
	for _, media := range rel.Media {
		if media.Pregap != nil {
			visit(*media.Pregap)
		}
		for _, one := range media.Tracks {
			visit(one)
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
