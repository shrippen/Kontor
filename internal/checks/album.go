// Package checks judges an album by its files. Pure.
package checks

import (
	"path"
	"regexp"
	"slices"
	"strings"

	"kontor/internal/model"
	"kontor/internal/wrkit"
)

// timed finds the time of a synced line, e.g. "[01:23.45]".
var timed = regexp.MustCompile(`(?m)^\s*\[\d+:\d{2}([.:]\d+)?\]`)

// Entry is what the catalogue keeps of a folder.
func Entry(folder model.Folder) model.Entry {
	out := model.Entry{Album: album(folder), Others: folder.Others, Lyrics: ofTracks(folder), Plain: plain(all(folder))}
	out.Picture, _ = picture(folder)
	for _, track := range folder.Tracks {
		out.Tracks = append(out.Tracks, model.TrackRow{
			Track:  light(track),
			Name:   path.Base(track.Place.Rel),
			Disc:   wrkit.Number(track.Tags, model.TagDisc),
			Number: wrkit.Number(track.Tags, model.TagTrack),
			Title:  wrkit.Get(track.Tags, model.TagTitle),
			Artist: wrkit.Get(track.Tags, model.TagArtist),
			Lyrics: wordsOf(track, out.Lyrics),
		})
		out.Loudless = out.Loudless || lacksLoudness(track, WithAlbum)
	}
	return out
}

// wordsOf says what lyrics a track has: what Navidrome would show, a file
// beside it before the tag.
func wordsOf(track model.Track, files []model.LyricFile) model.LyricsKind {
	side, ok := Sidecar(path.Base(track.Place.Rel), files)
	tag := lyrics(track.Tags)
	if !ok || (side.Text == "" && tag != model.LyricsNone) {
		return tag
	}
	return sidecarKind(side)
}

// all is the files of a folder, its tracks among them.
func all(folder model.Folder) []model.File {
	out := slices.Clone(folder.Others)
	for _, track := range folder.Tracks {
		out = append(out, model.File{Name: path.Base(track.Place.Rel)})
	}
	return out
}

// heavy are tags the catalogue leaves out. The fingerprint alone was more
// than half of it, and it can be computed from the sound again. Lyrics stay,
// so that they can be written back.
var heavy = []string{"ACOUSTID_FINGERPRINT"}

// light returns the track without its heavy tags.
func light(track model.Track) model.Track {
	tags := make(model.Tags, len(track.Tags))
	for name, values := range track.Tags {
		if !slices.Contains(heavy, name) {
			tags[name] = values
		}
	}
	track.Tags = tags
	return track
}

// album sums a folder up. What the album is called comes from its first
// track that can be read.
func album(folder model.Folder) model.Album {
	var tags model.Tags
	for _, track := range folder.Tracks {
		if track.Problem == "" {
			tags = track.Tags
			break
		}
	}

	out := model.Album{
		Folder:       folder.Place.Rel,
		Artist:       wrkit.Get(tags, model.TagAlbumArtist),
		Title:        wrkit.Get(tags, model.TagAlbum),
		Comment:      wrkit.Get(tags, model.TagAlbumComment),
		Year:         wrkit.Year(tags, model.TagDate),
		OriginalYear: wrkit.Year(tags, model.TagOriginalDate),
		Type:         strings.Join(wrkit.Values(tags, model.TagReleaseType), "; "),
		Label:        wrkit.Get(tags, model.TagLabel),
		Country:      wrkit.Get(tags, model.TagReleaseCountry),
		Genre:        strings.Join(wrkit.Values(tags, model.TagGenre), "; "),
		ReleaseID:    wrkit.Get(tags, model.TagReleaseID),
		Cover:        cover(folder),
		Tracks:       len(folder.Tracks),
		Expected:     expected(folder.Tracks),
	}
	sound := model.SoundOf(folder.Tracks, 0)
	out.Length, out.Codec, out.BitDepth = sound.Length, sound.Codec, sound.BitDepth
	for _, track := range folder.Tracks {
		if track.Problem != "" {
			out.Problems++
			continue
		}
		switch wordsOf(track, folder.Lyrics) {
		case model.LyricsSynced:
			out.Synced++
			out.Lyrics++
		case model.LyricsPlain:
			out.Lyrics++
		case model.LyricsInstrumental:
			out.Instrumental++
		}
	}
	return out
}

func lyrics(tags model.Tags) model.LyricsKind {
	text := wrkit.Get(tags, model.TagLyrics)
	switch {
	case strings.TrimSpace(text) == "":
		return model.LyricsNone
	case instrumental(text):
		return model.LyricsInstrumental
	case timed.MatchString(text):
		return model.LyricsSynced
	default:
		return model.LyricsPlain
	}
}

// instrumental tells lyrics that only say there is no singing:
// "[Instrumental]", "(instrumental)", "[00:00.00]Instrumental".
func instrumental(text string) bool {
	bare := strings.Trim(timed.ReplaceAllString(text, ""), " \t\n[]()♫")
	return strings.EqualFold(bare, "instrumental")
}

// coverName finds the cover among the files of an album, or "": any name
// Navidrome takes for one (A-15), in any case, the best first.
func coverName(files []model.File) string {
	name, best := "", -1
	for _, file := range files {
		rank := model.CoverRank(file.Name)
		if rank >= 0 && (best < 0 || rank < best) {
			name, best = file.Name, rank
		}
	}
	return name
}

func cover(folder model.Folder) model.CoverKind {
	_, ok := picture(folder)
	switch {
	case !ok:
		return model.CoverNone
	case coverName(folder.Others) != "":
		return model.CoverFile
	default:
		return model.CoverEmbedded
	}
}

// picture is where the cover is: the cover file, else the first track with
// a picture inside.
func picture(folder model.Folder) (model.Place, bool) {
	if name := coverName(folder.Others); name != "" {
		return model.Place{Root: folder.Place.Root, Rel: path.Join(folder.Place.Rel, name)}, true
	}
	for _, track := range folder.Tracks {
		if track.Pictures > 0 {
			return track.Place, true
		}
	}
	return model.Place{}, false
}

// expected adds up the totals of the discs that are there: "3 of 12" on
// disc 1 and "2 of 10" on disc 2 make 22. A disc missing as a whole does not
// show. Without a total on every disc there is nothing to say.
func expected(tracks []model.Track) int {
	totals := map[int]int{}
	for _, track := range tracks {
		disc := wrkit.Number(track.Tags, model.TagDisc)
		totals[disc] = max(totals[disc], trackTotal(track.Tags))
	}

	sum := 0
	for _, total := range totals {
		if total == 0 {
			return 0
		}
		sum += total
	}
	return sum
}

// trackTotal reads TRACKTOTAL, or the second half of "3/12".
func trackTotal(tags model.Tags) int {
	if total := wrkit.Number(tags, model.TagTrackTotal); total > 0 {
		return total
	}
	_, total, _ := strings.Cut(wrkit.Get(tags, model.TagTrack), "/")
	return wrkit.Number(model.Tags{model.TagTrackTotal: {total}}, model.TagTrackTotal)
}
