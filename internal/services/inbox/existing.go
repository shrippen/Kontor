package inbox

import (
	"cmp"
	"slices"
	"strings"

	"kontor/internal/model"
	"kontor/internal/services/change"
	"kontor/internal/services/prepare"
	"kontor/internal/wrkit"
)

// There is the album of the library a folder would come in again as, with
// both sounds to compare (E-10).
type There struct {
	Folder  string      // in the library
	Release string      // the release the import would be, the owner may replace it as that
	Kind    ThereKind   // how it was found
	Old     model.Sound // what the library holds
	New     model.Sound // what the inbox folder holds; no tracks: not known, no table
}

// ThereKind says how the album of the library was found.
type ThereKind int

const (
	// ThereFolder: it lies in the folder the import would take; storing fails.
	ThereFolder ThereKind = iota
	// ThereRelease: another folder holds the same release; storing adds it twice.
	ThereRelease
	// ThereNames: an album of the same artist and title is there, as another
	// release or without an ID; storing adds it beside that one.
	ThereNames
)

// Lacks says the album of the library has fewer tracks than the release it
// is of; of another release the tracks cannot be told.
func (t There) Lacks() bool { return t.Kind != ThereNames && t.Old.Tracks < t.New.Expected }

// Twice says storing the folder would add the album a second time.
func (t There) Twice() bool { return t.Kind != ThereFolder }

// asked is a row with its preview, as read and thereIn take them.
type asked struct {
	r       Result
	planned model.Change
}

// catalogue is what read loads of the library for many rows at once.
type catalogue struct {
	ofRelease map[string][]string
	sound     map[string]model.Sound
	named     map[string][]string // folders by nameOf
	// more are further names, by the ID of a release that is no hit of its row.
	more map[string][]string
}

// nameOf is what albums of the same artist and title share; "" if one lacks.
func nameOf(artist, title string) string {
	if artist == "" || title == "" {
		return ""
	}
	return wrkit.TitleKey(artist) + "\x00" + wrkit.TitleKey(title)
}

// namesOf are the names the library may have a release under.
func namesOf(c model.Candidate) []string {
	out := []string{nameOf(c.Artist, c.Title), nameOf(c.OtherArtist, c.Title)}
	for _, artist := range strings.Split(c.MoreArtists, "\n") {
		out = append(out, nameOf(artist, c.Title))
	}
	return out
}

// named finds the folders of the albums with these names (nameOf).
func (s *Service) named(names map[string]bool) (map[string][]string, error) {
	delete(names, "")
	out := map[string][]string{}
	if len(names) == 0 {
		return out, nil
	}
	err := s.albums.Names(func(folder, artist, title string) {
		if name := nameOf(artist, title); names[name] {
			out[name] = append(out[name], folder)
		}
	})
	return out, err
}

// read loads the catalogue for all rows in two rounds of queries (the
// folders of their releases and names, then the sound of every folder to look at),
// not in some per row.
func (s *Service) read(rows []asked) (catalogue, error) {
	var releases []string
	names := map[string]bool{}
	for _, row := range rows {
		if !askable(row.r.Import) {
			continue
		}
		release := chosen(row.r, row.planned)
		releases = append(releases, release.ReleaseID)
		for _, name := range namesOf(release) {
			names[name] = true
		}
	}
	more, err := s.keptNames(rows)
	if err != nil {
		return catalogue{}, err
	}
	for _, list := range more {
		for _, name := range list {
			names[name] = true
		}
	}
	cat := catalogue{more: more}
	if cat.ofRelease, err = s.albums.OfReleases(releases); err != nil {
		return cat, err
	}
	if cat.named, err = s.named(names); err != nil {
		return cat, err
	}

	var folders []string
	for _, row := range rows {
		if !askable(row.r.Import) {
			continue
		}
		folders = append(folders, tryFolders(row.r, row.planned, cat)...)
	}
	cat.sound, err = s.albums.Sounds(folders)
	return cat, err
}

// keptNames are the names (nameOf) of releases the owner chose that are no hit
// of their row, e.g. by an ID he typed: the row has only those its tags or its
// assignment tell. The answer kept for the release has all.
func (s *Service) keptNames(rows []asked) (map[string][]string, error) {
	out := map[string][]string{}
	for _, row := range rows {
		release := chosen(row.r, row.planned)
		hit := func(c model.Candidate) bool { return c.ReleaseID == release.ReleaseID }
		if !askable(row.r.Import) || release.ReleaseID == "" || slices.ContainsFunc(row.r.Candidates, hit) {
			continue
		}
		kept, err := s.prep.KeptNames(release.ReleaseID)
		if err != nil {
			return nil, err
		}
		kept.Title = release.Title
		out[release.ReleaseID] = namesOf(kept)
	}
	return out, nil
}

// tryFolders lists the folders a row's album may be in, best first: the
// folder its import ran into, the folder the preview names, the albums
// with the release's ID, those with its names.
func tryFolders(r Result, planned model.Change, cat catalogue) []string {
	release := chosen(r, planned)
	out := slices.Concat([]string{r.Existing, target(r, planned)}, cat.ofRelease[release.ReleaseID])
	for _, name := range append(namesOf(release), cat.more[release.ReleaseID]...) {
		out = append(out, cat.named[name]...)
	}
	return out
}

// target is the folder the preview names, "" if none or it is stale: a
// stale preview no longer says where the import would go.
func target(r Result, planned model.Change) string {
	if planned.ID != 0 && !r.Stale {
		return planned.Folder
	}
	return ""
}

// thereIn finds the album of the library the folder's release is in
// already: the folder its import ran into, the folder the preview names,
// an album with the release's ID, or one with its names. Nil when there is none, or the
// folder is held by an import (the album is its own).
func thereIn(r Result, planned model.Change, cat catalogue) *There {
	if !askable(r.Import) {
		return nil
	}
	release := chosen(r, planned)

	for _, folder := range tryFolders(r, planned, cat) {
		old, ok := cat.sound[folder]
		if folder == "" || !ok {
			continue
		}

		kind := ThereNames
		switch {
		case folder == r.Existing, folder == target(r, planned):
			kind = ThereFolder
		case slices.Contains(cat.ofRelease[release.ReleaseID], folder):
			kind = ThereRelease
		}
		return &There{Folder: folder, Release: release.ReleaseID, Kind: kind, Old: old, New: withExpected(r.Sound, release.Tracks)}
	}
	return nil
}

// withExpected is the sound of a folder with the number of tracks of the
// release it would become.
func withExpected(sound model.Sound, expected int) model.Sound {
	sound.Expected = expected
	return sound
}

// chosen is the release the row stands for: the one of the current
// preview, else the one the owner assigned the files to, else the best of
// the search; empty when there is none. A
// bootleg stands for no release, only for the names in its tags.
func chosen(r Result, planned model.Change) model.Candidate {
	if r.Bootleg {
		return r.tagged
	}
	if planned.ID != 0 && !r.Stale && len(planned.Steps) > 0 {
		wanted := change.Wanted(planned)
		// As planOf has it; without a report the tags name it.
		id := cmp.Or(r.PlanRelease, wrkit.Get(wanted, model.TagReleaseID))
		for _, c := range r.Candidates {
			if id != "" && c.ReleaseID == id {
				return prepare.WithNames(c, wanted)
			}
		}
		if id != "" {
			title := cmp.Or(wrkit.Get(wanted, model.TagAlbum), r.Album)
			return prepare.WithNames(model.Candidate{ReleaseID: id, Title: title}, wanted)
		}
	}
	if r.assigned.ReleaseID != "" {
		return r.assigned
	}
	if len(r.Candidates) == 0 {
		return model.Candidate{}
	}
	return r.Candidates[0]
}
