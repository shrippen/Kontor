package checks

import (
	"maps"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"kontor/internal/model"
	"kontor/internal/wrkit"
)

// Parts are the folders of albums that hold one album between them, as far as
// their names tell:
//
//	Ann/Fog, Ann/Fog/CD1, Ann/Fog/CD2
//	Ann/Fog (Disc 1), Ann/Fog (Disc 2)
type Parts struct {
	Folders []string
	Odd     bool // beside its discs lies a folder that is none
}

// Together sorts album folders into their parts. A folder that is nobody's
// part is alone.
func Together(folders []string) []Parts {
	groups, below := map[named][]string{}, map[string][]string{}
	for _, folder := range slices.Sorted(slices.Values(folders)) {
		key := partKey(folder)
		groups[key] = append(groups[key], folder)
		for up := path.Dir(folder); up != "."; up = path.Dir(up) {
			below[up] = append(below[up], folder)
		}
	}

	out := make([]Parts, 0, len(groups))
	for _, group := range groups {
		out = append(out, Parts{Folders: group, Odd: oddOne(group, below)})
	}
	slices.SortFunc(out, func(a, b Parts) int { return strings.Compare(a.Folders[0], b.Folders[0]) })
	return out
}

// partKey is what the parts of an album share: a disc folder goes by the one
// above it.
func partKey(folder string) named {
	if !IsDisc(path.Base(folder)) {
		return albumOf(folder)
	}
	if up := path.Dir(folder); up != "." {
		return albumOf(up)
	}
	return named{in: folder}
}

// oddOne says whether a folder that is no disc lies beside the discs of a group.
func oddOne(group []string, below map[string][]string) bool {
	for _, folder := range group {
		up := path.Dir(folder)
		if up == "." || !IsDisc(path.Base(folder)) {
			continue
		}
		for _, other := range below[up] {
			if path.Dir(other) != up || !IsDisc(path.Base(other)) {
				return true
			}
		}
	}
	return false
}

// Unclear says whether what lies beside the discs leaves open what the album
// is. entries are those of the folders. An album only named like a disc is
// none: "Ann/Bonus Beats" beside "Ann/Fog".
func (p Parts) Unclear(entries []model.Entry) bool {
	return p.Odd && !(len(entries) == 1 && ownName(entries[0]))
}

// ownName says whether a folder that reads like a disc is named after its own
// album, and after no number: "Bonus Beats" holding the album "Bonus Beats".
func ownName(part model.Entry) bool {
	name := path.Base(part.Album.Folder)
	if !IsDisc(name) || discDigits.MatchString(name) {
		return false
	}
	return slices.ContainsFunc(part.Tracks, func(t model.TrackRow) bool {
		return wrkit.TitleKey(wrkit.Get(t.Tags, model.TagAlbum)) == wrkit.TitleKey(name)
	})
}

// OwnFolder says whether the folder above the discs of an album is its own, and
// not that of the artist or of a genre: it lies not at the top, its name holds
// the title of the album, and more than words of the artist's name.
//
//	Ann/Sea (1999) yes   Ann no   Rock/The Ann no
func OwnFolder(folder string, entries []model.Entry) bool {
	if path.Dir(folder) == "." {
		return false
	}
	name, titled := nameWords(path.Base(folder)), false
	for _, entry := range entries {
		for _, track := range entry.Tracks {
			for _, tag := range []string{model.TagArtist, model.TagAlbumArtist} {
				artist := nameWords(strings.Join(wrkit.Values(track.Tags, tag), " "))
				if !slices.ContainsFunc(name, func(word string) bool { return !slices.Contains(artist, word) }) {
					return false
				}
			}
			title := nameWords(wrkit.CutDisc(wrkit.Get(track.Tags, model.TagAlbum)))
			titled = titled || len(title) > 0 && strings.Contains(spaced(name), spaced(title))
		}
	}
	return titled
}

// nameWords are the words of a name but for "the", which moves and gets lost:
// "Beatles, The" is "beatles".
func nameWords(name string) []string {
	sign := func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) && !unicode.IsMark(r) }
	words := strings.FieldsFunc(strings.ToLower(norm.NFC.String(name)), sign)
	return slices.DeleteFunc(words, func(word string) bool { return word == "the" })
}

// spaced joins words so that only whole ones are found in it.
func spaced(words []string) string { return " " + strings.Join(words, " ") + " " }

// Doubt is why an album gets no values of its own; the texts are
// loud.own.<doubt>.
type Doubt string

const (
	NoDoubt      Doubt = ""
	DoubtMissing Doubt = "missing" // a disc of it is not there
	DoubtUnread  Doubt = "unread"  // a file of it cannot be read
	DoubtUnclear Doubt = "unclear" // not sure that the folders are one album
)

// Whole says whether these folders surely hold all of one album: parts of the
// same name, and no disc number twice or left out.
func Whole(parts []model.Entry) Doubt {
	if len(parts) > 1 && !oneName(parts) {
		return DoubtUnclear
	}
	discs, total := map[int]bool{}, 0
	for _, part := range parts {
		own, most := discsIn(part)
		total = max(total, most)
		for disc := range own {
			if discs[disc] {
				return DoubtUnclear
			}
		}
		maps.Copy(discs, own)
	}

	highest := 0
	for disc := range discs {
		highest = max(highest, disc)
	}
	switch {
	case total > max(len(discs), 1), highest > max(len(discs), len(parts)):
		return DoubtMissing
	case total == 0 && len(parts) == 1 && isPart(parts[0].Album.Folder) && !ownName(parts[0]):
		return DoubtMissing // "CD1" alone: nothing says there is no CD2
	}
	return NoDoubt
}

// oneName says whether all parts are of one release, or of one album and artist.
func oneName(parts []model.Entry) bool {
	releases, names := map[string]int{}, map[[2]string]bool{}
	for _, part := range parts {
		i := slices.IndexFunc(part.Tracks, func(t model.TrackRow) bool { return t.Problem == "" })
		if i < 0 {
			continue
		}
		tags := part.Tracks[i].Tags
		if release := wrkit.Get(tags, model.TagReleaseID); release != "" {
			releases[release]++
		}
		album := wrkit.CutDisc(wrkit.Get(tags, model.TagAlbum))
		names[[2]string{model.AnyCaseForm(wrkit.Get(tags, model.TagAlbumArtist)), model.AnyCaseForm(album)}] = album != ""
	}
	if len(releases) > 1 {
		return false
	}
	for _, count := range releases {
		if count == len(parts) {
			return true
		}
	}
	named := slices.Collect(maps.Values(names))
	return len(named) == 1 && named[0]
}

// discsIn are the disc numbers of a folder, from its tags or else its name, and
// the number of discs its tags tell of.
func discsIn(part model.Entry) (discs map[int]bool, total int) {
	discs = map[int]bool{}
	for _, track := range part.Tracks {
		if wrkit.Get(track.Tags, model.TagDisc) != "" {
			discs[wrkit.Number(track.Tags, model.TagDisc)] = true
		}
		total = max(total, discTotal(track.Tags))
	}
	if len(discs) > 0 {
		return discs, total
	}
	if found := discDigits.FindStringSubmatch(path.Base(part.Album.Folder)); found != nil {
		disc, _ := strconv.Atoi(found[1]) // digits
		discs[disc] = true
	}
	return discs, total
}

// discDigits finds the number of a disc in the name of a folder: "CD_2".
var discDigits = regexp.MustCompile(`(?i)(?:disc|disk|cd)[\s._-]*(\d{1,2})\b`)

// discTotal reads DISCTOTAL, or the second half of "1/2".
func discTotal(tags model.Tags) int {
	if total := wrkit.Number(tags, model.TagDiscTotal); total > 0 {
		return total
	}
	_, total, ok := strings.Cut(wrkit.Get(tags, model.TagDisc), "/")
	if !ok {
		return 0
	}
	n, _ := strconv.Atoi(strings.TrimSpace(total)) // 0: says nothing
	return n
}

// isPart says whether the name of a folder says it is one disc of more.
func isPart(folder string) bool {
	name := strings.Join(strings.Fields(strings.ReplaceAll(path.Base(folder), "_", " ")), " ")
	return IsDisc(name) || wrkit.CutDisc(name) != name
}
