package library

import (
	"log/slog"
	"path"
	"regexp"
	"strings"

	"golang.org/x/text/unicode/norm"

	"kontor/internal/model"
)

// Shut are the folders the last scan had no right to look into, by path. The
// catalogue still has what it knew of them.
func (s *Service) Shut() (model.Shut, error) { return s.albums.Shut() }

// keepShut stores them before the scan stores or drops anything.
func (s *Service) keepShut(shut model.Shut) error {
	if shut != nil {
		slog.Warn("folders of the library cannot be read", "folders", shut)
	}
	return s.albums.SetShut(shut)
}

// discMark ends the name of a folder that is a disc: "CD1", "Fog (Disc 2)".
var discMark = regexp.MustCompile(`[\s\-–_,(\[]*(?:cd|dis[ck])[\s._-]*\d{1,3}[)\]]*$`)

// album is a folder without its disc, in a form to compare: "ann" and "fog" for
// "Ann/Fog (Disc 2)", "ann/fog" and "" for "Ann/Fog/CD1".
type album struct{ in, name string }

func albumOf(folder string) album {
	folder = strings.ToLower(norm.NFC.String(folder))
	return album{in: path.Dir(folder), name: discMark.ReplaceAllString(path.Base(folder), "")}
}

// discs are the albums a shut folder may be another disc of.
type discs struct {
	of   map[album]bool
	near map[string]bool // the folders one lies right in
}

func discsOf(shut model.Shut) discs {
	out := discs{of: map[album]bool{}, near: map[string]bool{}}
	for _, folder := range shut.Told() {
		one := albumOf(folder)
		out.of[one], out.near[one.in] = true, true
	}
	return out
}

// may says whether one of them may be a disc of the album in a folder.
//
//	Ann/Fog            Ann/Fog/CD2, Ann/Fog (CD 2)
//	Ann/Fog/CD1        Ann/Fog/CD2, Ann/Fog/Bonus
//	Ann/Fog (Disc 1)   Ann/Fog (Disc 2)
func (d discs) may(folder string) bool {
	own := albumOf(folder)
	return d.of[own] || d.of[album{in: strings.ToLower(norm.NFC.String(folder))}] || own.name == "" && d.near[own.in]
}

// known is what a shut folder leaves of an album and of where it belongs: no track is
// missing that may lie there, and no folder moves with one in it, or to one.
func known(c model.Card, want model.Wanted, shut model.ShutSet, others discs) (model.Card, model.Wanted) {
	if c.Tracks < c.Expected && others.may(c.Folder) {
		c.Expected = 0
	}
	if !want.NoPath && want.Path != "" && (shut.Touches(c.Folder) || shut.Touches(want.Path)) {
		want = model.Wanted{}
	}
	return c, want
}

// unseen parts what the catalogue has and the scan did not find: kept lies in a shut
// folder and stays as it is, the rest is gone.
func unseen(before, now map[string][]model.File, shut model.Shut) (kept map[string][]model.File, gone []string) {
	set := shut.Set()
	kept = map[string][]model.File{}
	for folder, list := range before {
		if _, ok := now[folder]; ok {
			continue
		}
		if set.Holds(folder) {
			kept[folder] = list
			continue
		}
		gone = append(gone, folder)
	}
	return kept, gone
}
