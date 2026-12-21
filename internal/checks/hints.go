package checks

import (
	"strings"

	"golang.org/x/text/unicode/norm"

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
	folder, path := norm.NFC.String(c.Folder), norm.NFC.String(want.Path)
	switch {
	case want.NoPath:
		add(model.HintNoPath)
	case path == "" || path == folder:
	case strings.EqualFold(path, folder):
		out = append(out, model.Hint{Kind: model.HintCase, Card: c, Want: want.Path})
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
	if c.Codec == codecMixed {
		add(model.HintMixed)
	}
	if c.ReleaseID == "" {
		add(model.HintNoID)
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
		id := c.ReleaseID + "\n" + contents[c.Folder]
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

// Clashes names every album whose release ID another folder carries with
// other tracks: one of them is tagged as a release it is not, e.g. a
// stray track next to the whole album.
func Clashes(cards []model.Card, contents map[string]string) []model.Hint {
	albums := map[string][]model.Card{}    // release ID → its albums
	tracks := map[string]map[string]bool{} // release ID → their contents
	var ids []string
	for _, c := range cards {
		content, ok := contents[c.Folder]
		if c.ReleaseID == "" || !ok {
			continue
		}
		if tracks[c.ReleaseID] == nil {
			ids = append(ids, c.ReleaseID)
			tracks[c.ReleaseID] = map[string]bool{}
		}
		albums[c.ReleaseID] = append(albums[c.ReleaseID], c)
		tracks[c.ReleaseID][content] = true
	}

	var out []model.Hint
	for _, id := range ids {
		if len(tracks[id]) < 2 {
			continue
		}
		for _, c := range albums[id] {
			out = append(out, model.Hint{Kind: model.HintClash, Card: c})
		}
	}
	return out
}
