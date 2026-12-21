package checks

import (
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"kontor/internal/model"
)

// lyricExt is the side file Navidrome reads lyrics from.
const lyricExt = ".lrc"

// place reads disc and track from the start of a file name, as the path
// rules write it: "01.04  Byron Lee - Jump Up.lrc" is disc 1, track 4.
var place = regexp.MustCompile(`^(\d+)\.(\d+)`)

// Strays finds the lyrics a move left behind and the album they belong
// to (S-04): a leftover folder whose name only one album folder has, e.g.
// "Soundtracks/[1962] Dr. No" and "John Barry/[1962] Dr. No". A lyric
// belongs to the audio file with the same disc and track; Taken counts
// those that already have one. albums holds every album's files, bare
// the files of the folders without music.
func Strays(rest map[string]int, albums, bare map[string][]model.File) map[string]model.Stray {
	byName := map[string][]string{} // last folder name → album folders
	for folder := range albums {
		byName[path.Base(folder)] = append(byName[path.Base(folder)], folder)
	}

	out := map[string]model.Stray{}
	for top := range rest {
		owners := byName[path.Base(top)]
		if len(owners) != 1 {
			continue
		}
		stray := model.Stray{Album: owners[0]}
		for folder, list := range bare {
			if folder != top && !strings.HasPrefix(folder, top+"/") {
				continue
			}
			for _, file := range list {
				count(&stray, file.Name, albums[stray.Album])
			}
		}
		if stray.Lyrics > 0 {
			out[top] = stray
		}
	}
	return out
}

// count adds one lyric file to the stray if exactly one audio file of the
// album has its disc and track; a lyric, note or picture there is none.
func count(stray *model.Stray, name string, album []model.File) {
	if !strings.EqualFold(filepath.Ext(name), lyricExt) {
		return
	}
	disc, track, ok := discTrack(name)
	if !ok {
		return
	}

	var match string
	for _, file := range album {
		d, t, ok := discTrack(file.Name)
		if !ok || d != disc || t != track || leftoverExts[strings.ToLower(filepath.Ext(file.Name))] {
			continue
		}
		if match != "" {
			return // two files at one place: which one is unclear
		}
		match = file.Name
	}
	if match == "" {
		return
	}

	stray.Lyrics++
	side := strings.TrimSuffix(match, filepath.Ext(match)) + lyricExt
	for _, file := range album {
		if file.Name == side {
			stray.Taken++
			return
		}
	}
}

func discTrack(name string) (disc, track int, ok bool) {
	m := place.FindStringSubmatch(name)
	if m == nil {
		return 0, 0, false
	}
	disc, _ = strconv.Atoi(m[1])
	track, _ = strconv.Atoi(m[2])
	return disc, track, true
}

// Lyrics proposes moving the lyrics a move left behind to their album, if
// the catalogue still has it and no album came into their folder since.
func Lyrics(strays map[string]model.Stray, cards []model.Card) []model.Hint {
	byFolder := make(map[string]model.Card, len(cards))
	for _, c := range cards {
		byFolder[c.Folder] = c
	}

	out := make([]model.Hint, 0, len(strays))
	for folder, s := range strays {
		card, ok := byFolder[s.Album]
		if _, isAlbum := byFolder[folder]; !ok || isAlbum {
			continue
		}
		out = append(out, model.Hint{Kind: model.HintLyrics, Card: card, From: folder, Files: s.Lyrics, Taken: s.Taken})
	}
	return out
}
