package albumcare

import (
	"maps"
	"path"
	"slices"
	"strings"

	"kontor/internal/checks"
	"kontor/internal/model"
)

// Where the rules name disc folders of their own, a folder of the album may
// get another one below the new folder. All in it goes along:
//
//	Cy/Old/{CD1/{1.flac,cover.jpg}, CD2/2.flac}
//	  ─► Cy/Big/{Disc 01/{01.flac,cover.jpg}, Disc 02/01.flac}
//
// What Kontor knows of a folder goes to each folder its tracks go to (package
// repos). That must be told apart again by an undo.

// discMoves are the folders of an album that go as one into another one below the
// new folder: "CD1" → "Disc 01".
type discMoves map[string]string

// of is where a file goes that is no track and no lyrics of one, from the
// folder in of the album.
func (d discMoves) of(in, name string) string {
	to, moves := d[in]
	if !moves {
		return name
	}
	if in == "." {
		return path.Join(to, name)
	}
	return path.Join(to, strings.TrimPrefix(name, in+"/"))
}

// folderOf is the folder of the album a file lies in or below, "." for none
// but the folder itself.
func (a AlbumMove) folderOf(name string) string {
	for up := path.Dir(name); up != "."; up = path.Dir(up) {
		if slices.Contains(a.folders, path.Join(a.Folder, up)) {
			return up
		}
	}
	return "."
}

// Where the tracks of a folder part into several, as two discs that lie flat,
// each goes with its lyrics. What an import puts beside the tracks (cover, cue,
// log) goes where an import puts it, with the first disc of the album; all else
// goes to the folder of the album, above the discs:
//
//	Cy/Old/{1.flac, 2.flac, cover.jpg, booklet.pdf}
//	  ─► Cy/Big/{Disc 01/{01.flac, cover.jpg}, Disc 02/01.flac, booklet.pdf}
//	Cy/Old/CD1/{1.flac, 2.flac, booklet.pdf}
//	  ─► Cy/Big/{Disc 01/01.flac, Disc 02/01.flac, booklet.pdf}

// parting are the folders of an album whose tracks part.
type parting struct {
	folders map[string]bool
	first   string // the folder of the album's first disc: "Disc 01"
}

// of is where a file goes that is no track and no lyrics of one, from the
// folder in that parts.
func (p parting) of(in, name string) string {
	base := path.Base(name)
	placed := model.CoverRank(base) >= 0 || slices.Contains(model.SheetExts, strings.ToLower(path.Ext(base)))
	if placed && path.Dir(name) == in && !strings.HasPrefix(base, ".") {
		return path.Join(p.first, base)
	}
	return strings.TrimPrefix(name, in+"/")
}

// discDirs leaves the album out where two of its folders would become one, or
// a file of a folder whose tracks part has no one disc to go to.
func discDirs(move AlbumMove, tracks []heard, names map[string]string, found []model.File) (discMoves, parting, error) {
	goes := map[string]map[string]bool{} // folder of the album → those its tracks go to
	for rel, to := range names {
		in := path.Dir(rel)
		if goes[in] == nil {
			goes[in] = map[string]bool{}
		}
		goes[in][path.Dir(to)] = true
	}

	out, parts, taken := discMoves{}, parting{folders: map[string]bool{}}, map[string]bool{}
	for _, in := range slices.Sorted(maps.Keys(goes)) {
		into := slices.Sorted(maps.Keys(goes[in]))
		for _, to := range into {
			folder := path.Join(move.To, to)
			other := folder != path.Join(move.Folder, in) && slices.Contains(move.folders, folder)
			if taken[model.AnyCaseForm(to)] || other {
				return nil, parts, &leftOut{why: skipMerged, other: in}
			}
			taken[model.AnyCaseForm(to)] = true
		}

		if len(into) == 1 {
			if into[0] != in {
				out[in] = into[0]
			}
			continue
		}
		// Tracks that stay would lose what Kontor knows to those that go.
		if move.To == move.Folder && slices.Contains(into, in) {
			return nil, parts, &leftOut{why: skipDivided, other: path.Join(move.Folder, in)}
		}
		if name := torn(in, names, found); name != "" {
			return nil, parts, &leftOut{why: skipDivided, other: name}
		}
		parts.folders[in] = true
	}
	if len(parts.folders) == 0 {
		return out, parts, nil
	}
	first, err := firstDisc(tracks, names)
	parts.first = first
	return out, parts, err
}

// firstDisc is where the tracks of the lowest disc of the album go. Each track
// must name its disc.
func firstDisc(tracks []heard, names map[string]string) (string, error) {
	out, lowest := "", 0
	for _, t := range tracks {
		if t.disc == 0 {
			return "", &leftOut{why: skipDivided, other: t.rel}
		}
		if lowest == 0 || t.disc < lowest {
			out, lowest = path.Dir(names[t.rel]), t.disc
		}
	}
	return out, nil
}

// torn is a lyric file of a folder that tracks of two discs could take, or "".
func torn(in string, names map[string]string, found []model.File) string {
	goes := map[string]map[string]bool{} // stem → folders of its tracks
	for rel, to := range names {
		stem := stemOf(rel)
		if goes[stem] == nil {
			goes[stem] = map[string]bool{}
		}
		goes[stem][path.Dir(to)] = true
	}
	for _, file := range found {
		if path.Dir(file.Name) == in && checks.IsLyric(file.Name) && len(goes[stemOf(file.Name)]) > 1 {
			return file.Name
		}
	}
	return ""
}

// apart leaves the album out where a disc folder it makes would lie beside one
// that differs only in case or form, or where a file has its name. dests are
// the new names of all files, empty the folders without a file there.
func apart(made, dests, empty []string) error {
	files := map[string]bool{}
	there := spellings{}
	for _, folder := range empty {
		there.add(folder)
	}
	for _, dest := range dests {
		files[model.AnyCaseForm(dest)] = true
		there.add(path.Dir(dest))
	}

	for _, dir := range made {
		if files[model.AnyCaseForm(dir)] {
			return &leftOut{why: skipNames, other: dir}
		}
		if other := there.other(dir); other != "" {
			return &leftOut{why: skipSpelling, other: other}
		}
	}
	return nil
}

// ontoFolder leaves the album out where a file is to take the name of a folder
// that stands until its files have left it: "CD1/CD1" cannot become "CD1".
// dests are those of found, in order.
func ontoFolder(found []model.File, dests, empty []string) error {
	standing := map[string]bool{}
	for _, folder := range empty {
		standing[model.AnyCaseForm(folder)] = true
	}
	for _, file := range found {
		for up := path.Dir(file.Name); up != "."; up = path.Dir(up) {
			standing[model.AnyCaseForm(up)] = true
		}
	}

	for i, dest := range dests {
		if dest != found[i].Name && standing[model.AnyCaseForm(dest)] {
			return &leftOut{why: skipNames, other: dest}
		}
	}
	return nil
}
