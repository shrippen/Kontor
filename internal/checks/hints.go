package checks

import (
	"slices"
	"strings"

	"kontor/internal/model"
)

// earliestYear is the first year a release date may plausibly have; an
// earlier one is usually a typing error such as 0001.
const earliestYear = 1900

// Hints proposes the maintenance an album needs, in the order of
// model.HintKinds; want is where the path rules want it.
func Hints(c model.Card, want model.Wanted) []model.Hint {
	var out []model.Hint
	add := func(kind model.HintKind) { out = append(out, model.Hint{Kind: kind, Card: c}) }

	// Folders: a difference only in capitals is its own kind, as it is
	// often a spelling the owner chose and is renamed differently. Names
	// equal but for their Unicode form ("ö" as one or two code points)
	// look the same and are left alone.
	folder, path := model.FolderForm(c.Folder), model.FolderForm(want.Path)
	switch {
	case want.NoPath:
		add(model.HintNoPath)
	case path == "" || path == folder:
	case model.SameAnyCase(want.Path, c.Folder):
		out = append(out, model.Hint{Kind: model.HintCase, Card: c, Want: want.Path})
	case want.Rule != "":
		out = append(out, model.Hint{Kind: model.HintRule, Card: c, Want: want.Path, Rule: want.Rule})
	default:
		out = append(out, model.Hint{Kind: model.HintFolder, Card: c, Want: want.Path})
	}

	if c.Tracks < c.Expected {
		add(model.HintTracks)
	}
	if c.Problems > 0 {
		add(model.HintUnreadable)
	}
	if c.Cover == model.CoverNone {
		add(model.HintCover)
	}
	if c.Year < earliestYear {
		add(model.HintYear)
	}
	if c.Codec == model.CodecMixed {
		add(model.HintMixed)
	}
	if c.ReleaseID == "" {
		add(model.HintNoID)
	}
	if words := Words(c); words == model.WordsMissing || words == model.WordsPartial {
		add(model.HintNoLyrics)
	}
	return out
}

// DamagedHints names each album still in the catalogue that has damaged
// files (Z-02).
func DamagedHints(damaged map[string][]model.Damaged, cards []model.Card) []model.Hint {
	return fileHints(damaged, cards, func(c model.Card, files []model.Damaged) model.Hint {
		return model.Hint{Kind: model.HintDamaged, Card: c, Damaged: files}
	})
}

// EndingHints names each album still in the catalogue that has files whose
// extension does not fit their content (#288).
func EndingHints(misnamed map[string][]model.Misnamed, cards []model.Card) []model.Hint {
	return fileHints(misnamed, cards, func(c model.Card, files []model.Misnamed) model.Hint {
		return model.Hint{Kind: model.HintEnding, Card: c, Misnamed: files}
	})
}

// fileHints names each album of cards that found has files of, by folder;
// an album gone from the catalogue is in no card.
func fileHints[T any](found map[string][]T, cards []model.Card, hint func(model.Card, []T) model.Hint) []model.Hint {
	var out []model.Hint
	for _, c := range cards {
		if files := found[c.Folder]; len(files) > 0 {
			out = append(out, hint(c, files))
		}
	}
	return out
}

// Twins names every album whose MusicBrainz release lies in another
// folder too with the same tracks: the halves of a release on CD1 and
// CD2 are no copies. contents holds each folder's tracks as one text.
func Twins(cards []model.Card, contents map[string]string) []model.Hint {
	folders := map[string][]model.Card{} // release ID and tracks → albums
	var ids []string
	for _, c := range cards {
		if c.ReleaseID == "" {
			continue
		}
		id := c.ReleaseID + "\n" + onDisc1(contents[c.Folder])
		if len(folders[id]) == 0 {
			ids = append(ids, id)
		}
		folders[id] = append(folders[id], c)
	}

	var out []model.Hint
	for _, id := range ids {
		if len(folders[id]) < 2 {
			continue
		}
		for _, c := range folders[id] {
			out = append(out, model.Hint{Kind: model.HintTwin, Card: c})
		}
	}
	return out
}

// onDisc1 reads disc 0, a file without DISCNUMBER, as disc 1, as the
// catalogue does: a copy tagged anew is still a copy of the old one.
// "0.1 A" becomes "1.1 A"; the lines are sorted again.
func onDisc1(contents string) string {
	lines := strings.Split(contents, "\n")
	for i, line := range lines {
		if rest, ok := strings.CutPrefix(line, "0."); ok {
			lines[i] = "1." + rest
		}
	}
	slices.Sort(lines)
	return strings.Join(lines, "\n")
}

// Clashes names every album whose release ID another folder carries with
// another title at the same place (disc and number): one of them is
// tagged as a release it is not. Halves on CD1 and CD2, a copy of
// single tracks and a track without disc or number are none. contents
// holds each folder's tracks, one "disc.number title" per line.
func Clashes(cards []model.Card, contents map[string]string) []model.Hint {
	albums := map[string][]model.Card{} // release ID → its albums
	var ids []string
	for _, c := range cards {
		if _, ok := contents[c.Folder]; c.ReleaseID == "" || !ok {
			continue
		}
		if len(albums[c.ReleaseID]) == 0 {
			ids = append(ids, c.ReleaseID)
		}
		albums[c.ReleaseID] = append(albums[c.ReleaseID], c)
	}

	var out []model.Hint
	for _, id := range ids {
		for _, c := range clashing(albums[id], contents) {
			out = append(out, model.Hint{Kind: model.HintClash, Card: c})
		}
	}
	return out
}

// clashing returns the albums of one release that hold another title at
// a place another of them holds too.
func clashing(albums []model.Card, contents map[string]string) []model.Card {
	titles := map[string]map[string]bool{} // place → titles there
	places := make([]map[string]string, len(albums))
	for i, c := range albums {
		places[i] = map[string]string{}
		for _, line := range strings.Split(contents[c.Folder], "\n") {
			place, title, _ := strings.Cut(line, " ")
			if strings.HasPrefix(place, "0.") || strings.HasSuffix(place, ".0") {
				continue // no disc or track number: no place to compare
			}
			title = strings.ToLower(strings.TrimSpace(title)) // "Nessun Dorma" is "nessun dorma"
			places[i][place] = title
			if titles[place] == nil {
				titles[place] = map[string]bool{}
			}
			titles[place][title] = true
		}
	}

	var out []model.Card
	for i, c := range albums {
		for place := range places[i] {
			if len(titles[place]) > 1 {
				out = append(out, c)
				break
			}
		}
	}
	return out
}
