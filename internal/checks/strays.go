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
// belongs to the audio file with the same disc, track and title. Lyrics
// counts those tracks, Taken the ones that already have a lyric. albums
// holds every album's files, bare the files of the folders without music.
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
		album := albums[owners[0]]
		tracks := map[string]bool{} // audio files with a lyric here
		for folder, list := range bare {
			if folder != top && !strings.HasPrefix(folder, top+"/") {
				continue
			}
			for _, file := range list {
				if track := owner(file.Name, album); track != "" {
					tracks[track] = true
				}
			}
		}
		if len(tracks) > 0 {
			out[top] = model.Stray{Album: owners[0], Lyrics: len(tracks), Taken: taken(tracks, album)}
		}
	}
	return out
}

// owner is the audio file of the album a lyric file belongs to: the only
// one with its disc and track, and its title at the end of the lyric's
// name ("01.04  Byron Lee - Jump Up.lrc" for "01.04 - Jump Up.flac").
// "" when none fits; a lyric, note or picture there is no audio file.
func owner(name string, album []model.File) string {
	if !strings.EqualFold(filepath.Ext(name), lyricExt) {
		return ""
	}
	disc, track, ok := discTrack(name)
	if !ok {
		return ""
	}

	var match string
	for _, file := range album {
		d, t, ok := discTrack(file.Name)
		if !ok || d != disc || t != track || leftoverExts[strings.ToLower(filepath.Ext(file.Name))] {
			continue
		}
		if match != "" {
			return "" // two files at one place: which one is unclear
		}
		match = file.Name
	}

	// The whole title: "Up" is not "Jump Up".
	lyric, title := strings.ToLower(titleOf(name)), strings.ToLower(titleOf(match))
	if match == "" || title == "" || (lyric != title && !strings.HasSuffix(lyric, " - "+title)) {
		return ""
	}
	return match
}

// taken counts the audio files that already have a lyric beside them.
func taken(tracks map[string]bool, album []model.File) int {
	names := make(map[string]bool, len(album))
	for _, file := range album {
		names[file.Name] = true
	}
	n := 0
	for track := range tracks {
		if names[stem(track)+lyricExt] {
			n++
		}
	}
	return n
}

// stem is a file name without its extension.
func stem(name string) string { return strings.TrimSuffix(name, filepath.Ext(name)) }

// titleOf is the title in a track's file name: "Jump Up" in
// "01.04 - Jump Up.flac".
func titleOf(name string) string {
	return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(place.ReplaceAllString(stem(name), "")), "-"))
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
