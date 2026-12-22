package match

import (
	"path"
	"strings"

	"kontor/internal/model"
	"kontor/internal/wrkit"
)

// titleFiles are the files that go with the track of their name.
var titleFiles = map[string]bool{".lrc": true, ".elrc": true, ".txt": true}

// none is the group of a file that stays where it is.
const none = -1

// Parts is Albums for an inbox folder that also says which files each album
// takes when the folder is split (E-12). names are all files below folder.
// An album takes its tracks, the lyrics named like one of them, and all of
// a subfolder whose tracks are all its own. What no album takes is noted in
// the first group (Stays). A folder of one album gets no files.
//
//	01 A.flac 01 A.lrc -> A    CD2/{02 B.flac, back.jpg} -> B    cover.jpg -> stays
func Parts(folder string, tracks []model.Track, names []string) []model.Group {
	groups, of := members(tracks)
	if len(groups) < 2 {
		return groups
	}

	track := map[string]int{} // by name below the folder
	titles := map[string]int{}
	dirs := map[string]int{}
	for i, t := range tracks {
		name := strings.TrimPrefix(t.Place.Rel, folder+"/")
		track[name] = of[i]
		agree(titles, wrkit.NameKey(name), of[i])
		for dir := path.Dir(name); dir != "."; dir = path.Dir(dir) {
			agree(dirs, dir, of[i])
		}
	}

	files := make([][]string, len(groups))
	var rest []string
	for _, name := range names {
		group, isTrack := track[name]
		if !isTrack {
			group = groupOf(name, titles, dirs)
		}
		if group != none {
			files[group] = append(files[group], name)
			continue
		}
		rest = append(rest, name)
	}

	for i := range groups {
		groups[i].Files = model.JoinNames(files[i])
	}
	groups[0].Stays = model.JoinNames(rest)
	return groups
}

// agree notes the group of a key; a key two groups claim has none.
func agree(known map[string]int, key string, group int) {
	if before, ok := known[key]; ok && before != group {
		group = none
	}
	known[key] = group
}

// groupOf is the group a file that is no track goes with, or none.
func groupOf(name string, titles, dirs map[string]int) int {
	if titleFiles[strings.ToLower(path.Ext(name))] {
		if group, ok := titles[wrkit.NameKey(name)]; ok {
			return group
		}
	}

	// The nearest subfolder that holds tracks speaks for what lies in it.
	for dir := path.Dir(name); dir != "."; dir = path.Dir(dir) {
		if group, ok := dirs[dir]; ok {
			return group
		}
	}
	return none
}
