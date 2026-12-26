package checks

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"unicode"

	"kontor/internal/model"
	"kontor/internal/wrkit"
)

// Names written in several ways (T-04). Two spellings are of one group when
// they differ only in case, signs or Unicode form ("AC/DC", "ac dc"), or the
// files give them the same MusicBrainz artist.

// nameTags are the tags of one kind of artist: the text shown, the names one
// by one, their IDs in the same order, and the name to sort by.
type nameTags struct{ text, list, ids, sort string }

var artistTags = []nameTags{
	{model.TagAlbumArtist, "ALBUMARTISTS", model.TagAlbumArtistID, "ALBUMARTISTSORT"},
	{model.TagArtist, "ARTISTS", "MUSICBRAINZ_ARTISTID", "ARTISTSORT"},
}

// Spellings collects the names of the tracks.
type Spellings struct {
	names map[model.NameKind]map[string]*spelled
}

// spelled is what is seen of one spelling.
type spelled struct {
	tracks  int
	folders map[string]bool
	ids     map[string]bool
	sorts   map[string]bool
}

// NewSpellings returns an empty collection.
func NewSpellings() *Spellings {
	return &Spellings{names: map[model.NameKind]map[string]*spelled{model.NameArtist: {}, model.NameGenre: {}}}
}

// Add takes in the tags of a track in the album of folder.
func (s *Spellings) Add(folder string, tags model.Tags) {
	seen := map[*spelled]bool{}
	note := func(kind model.NameKind, name string) *spelled {
		one := s.names[kind][name]
		if one == nil {
			one = &spelled{folders: map[string]bool{}, ids: map[string]bool{}, sorts: map[string]bool{}}
			s.names[kind][name] = one
		}
		one.folders[folder] = true
		if !seen[one] {
			seen[one] = true
			one.tracks++
		}
		return one
	}

	for _, genre := range wrkit.Values(tags, model.TagGenre) {
		note(model.NameGenre, genre)
	}
	for _, of := range artistTags {
		text := wrkit.Values(tags, of.text)
		names := wrkit.Values(tags, of.list)
		if len(names) == 0 {
			names = text
		}
		ids := wrkit.Values(tags, of.ids)
		sorts := wrkit.Values(tags, of.sort)
		for i, name := range names {
			one := note(model.NameArtist, name)
			if len(ids) == len(names) {
				one.ids[ids[i]] = true
			}
			// Only a sort name that can be of no other counts.
			if len(names) == 1 && len(text) == 1 && text[0] == name && len(sorts) == 1 {
				one.sorts[sorts[0]] = true
			}
		}
	}
}

// Groups returns the names of one kind that are written in several ways, those
// of the most albums first.
func (s *Spellings) Groups(kind model.NameKind) []model.SpellingGroup {
	all := s.names[kind]
	names := slices.Sorted(maps.Keys(all))

	// Union of those that share a key, directly or through others.
	root := map[string]string{}
	var find func(string) string
	find = func(name string) string {
		if up, ok := root[name]; ok && up != name {
			root[name] = find(up)
			return root[name]
		}
		return name
	}
	owner := map[string]string{}
	join := func(key, name string) {
		first, ok := owner[key]
		if !ok {
			owner[key] = name
			return
		}
		if a, b := find(first), find(name); a != b {
			root[b] = a
		}
	}
	for _, name := range names {
		join("name "+wrkit.TitleKey(name), name)
		for id := range all[name].ids {
			if id != model.VariousArtistsID {
				join("id "+id, name)
			}
		}
	}

	grouped := map[string][]string{}
	for _, name := range names {
		grouped[find(name)] = append(grouped[find(name)], name)
	}
	var out []model.SpellingGroup
	for _, members := range grouped {
		if len(members) > 1 {
			out = append(out, groupOf(kind, members, all))
		}
	}
	slices.SortFunc(out, func(a, b model.SpellingGroup) int {
		return cmp.Or(cmp.Compare(b.Spellings[0].Albums, a.Spellings[0].Albums), cmp.Compare(a.Spellings[0].Name, b.Spellings[0].Name))
	})
	return out
}

func groupOf(kind model.NameKind, members []string, all map[string]*spelled) model.SpellingGroup {
	out := model.SpellingGroup{Kind: kind}
	ids := map[string]bool{}
	for _, name := range members {
		one := all[name]
		spelling := model.Spelling{Name: name, Albums: len(one.folders), Tracks: one.tracks, Folders: slices.Sorted(maps.Keys(one.folders))}
		if len(one.sorts) == 1 {
			spelling.Sort = slices.Collect(maps.Keys(one.sorts))[0]
		}
		out.Spellings = append(out.Spellings, spelling)
		maps.Copy(ids, one.ids)
	}
	out.IDs = slices.Sorted(maps.Keys(ids))
	slices.SortFunc(out.Spellings, func(a, b model.Spelling) int {
		return cmp.Or(cmp.Compare(b.Albums, a.Albums), cmp.Compare(b.Tracks, a.Tracks), cmp.Compare(a.Name, b.Name))
	})
	return out
}

// Proposed is the spelling to offer. With English names, that of an artist in
// another script is the English one: from english (by MusicBrainz ID), else
// from the files. Else the most frequent.
func Proposed(group model.SpellingGroup, english map[string]string, language model.ArtistNames) string {
	most := group.Spellings[0].Name
	if language != model.NamesEnglish || group.Kind != model.NameArtist {
		return most
	}
	for _, id := range group.IDs {
		if name := english[id]; name != "" {
			return name
		}
	}
	foreign := slices.ContainsFunc(group.Spellings, func(s model.Spelling) bool { return !latin(s.Name) })
	i := slices.IndexFunc(group.Spellings, func(s model.Spelling) bool { return latin(s.Name) })
	if foreign && i >= 0 {
		return group.Spellings[i].Name
	}
	return most
}

func latin(name string) bool {
	return !strings.ContainsFunc(name, func(r rune) bool { return unicode.IsLetter(r) && !unicode.Is(unicode.Latin, r) })
}

// EnglishNames are the artists of a release whose English name is another than
// the one it leads with, by their MusicBrainz ID.
func EnglishNames(release model.Release) map[string]string {
	out := map[string]string{}
	english := English(release)
	for t, track := range english.Tracks {
		if t >= len(release.Tracks) {
			break
		}
		for _, of := range artistTags {
			names, ids := track.Tags[of.list], track.Tags[of.ids]
			was := release.Tracks[t].Tags[of.list]
			if len(names) != len(ids) || len(names) != len(was) {
				continue
			}
			for i, name := range names {
				if name != was[i] {
					out[ids[i]] = name
				}
			}
		}
	}
	return out
}

// Rename is a spelling that becomes another.
type Rename struct {
	Kind model.NameKind
	From []string // the spellings to replace
	To   string
	Sort string // the sort name that goes with To, "" to leave them
}

// Respell returns the tags of a track that change with a rename. A joined
// credit as "ann feat. Bo" keeps its words; only the name in it changes.
func Respell(tags model.Tags, rename Rename) model.Tags {
	out := model.Tags{}
	if rename.Kind == model.NameGenre {
		respellList(out, tags, model.TagGenre, rename)
		return out
	}
	for _, of := range artistTags {
		respellList(out, tags, of.list, rename)
		respellText(out, tags, of, rename)
	}
	return out
}

// under are the names a file has a tag under, as "ALBUM_ARTIST".
func under(tags model.Tags, name string) []string {
	var out []string
	for other := range tags {
		if wrkit.NormKey(other) == wrkit.NormKey(name) {
			out = append(out, other)
		}
	}
	return out
}

// respellList replaces whole values; two that become one are written once.
func respellList(out, tags model.Tags, name string, rename Rename) {
	for _, own := range under(tags, name) {
		var values []string
		changed := false
		for _, value := range tags[own] {
			if slices.Contains(rename.From, value) {
				value, changed = rename.To, true
			}
			// Genres are a set; artists keep their places beside their IDs.
			if rename.Kind == model.NameGenre && slices.Contains(values, value) {
				continue
			}
			values = append(values, value)
		}
		if changed {
			out[own] = values
		}
	}
}

// respellText changes the shown artist and its sort name.
func respellText(out, tags model.Tags, of nameTags, rename Rename) {
	list := wrkit.Values(tags, of.list)
	for _, own := range under(tags, of.text) {
		values := slices.Clone(tags[own])
		for i, value := range values {
			if slices.Contains(rename.From, value) {
				values[i] = rename.To
				continue
			}
			for _, from := range rename.From {
				if within(list, from) {
					values[i] = replaceWord(values[i], from, rename.To)
				}
			}
		}
		if !slices.Equal(values, tags[own]) {
			out[own] = values
		}
	}

	sorts := under(tags, of.sort)
	text := wrkit.Values(tags, of.text)
	if rename.Sort == "" || len(text) != 1 || text[0] != rename.To && !slices.Contains(rename.From, text[0]) {
		return
	}
	for _, own := range sorts {
		if !slices.Equal(tags[own], []string{rename.Sort}) {
			out[own] = []string{rename.Sort}
		}
	}
}

// within says whether name is one of the listed artists and part of no other
// of them, so that it can be found in the joined text.
func within(list []string, name string) bool {
	return slices.Contains(list, name) && !slices.ContainsFunc(list, func(other string) bool {
		return other != name && strings.Contains(other, name)
	})
}

// replaceWord replaces name where no letter or digit touches it. Where to
// stands around it already, that is written as to: "Beatles" → "The Beatles"
// leaves "The Beatles" as it is.
func replaceWord(text, name, to string) string {
	var out strings.Builder
	joined := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }
	for {
		i := strings.Index(text, name)
		if i < 0 {
			return out.String() + text
		}
		end := i + len(name)
		if start, ok := standing(text, i, name, to); ok {
			out.WriteString(text[:start] + to)
			text = text[start+len(to):]
			continue
		}
		before, after := []rune(text[:i]), []rune(text[end:])
		if len(before) > 0 && joined(before[len(before)-1]) || len(after) > 0 && joined(after[0]) {
			out.WriteString(text[:end])
		} else {
			out.WriteString(text[:i] + to)
		}
		text = text[end:]
	}
}

// standing says where to begins in text, if it is there around the name found
// at i, however its letters are written.
func standing(text string, i int, name, to string) (int, bool) {
	for at := 0; at+len(name) <= len(to); at++ {
		start := i - at
		if start >= 0 && start+len(to) <= len(text) && to[at:at+len(name)] == name && strings.EqualFold(text[start:start+len(to)], to) {
			return start, true
		}
	}
	return 0, false
}
