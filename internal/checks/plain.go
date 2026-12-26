package checks

import (
	"path/filepath"
	"slices"
	"strings"

	"kontor/internal/model"
	"kontor/internal/wrkit"
)

// plainExt is the lyrics format Navidrome reads as plain text.
const plainExt = ".txt"

// Plains counts the plain lyrics of each album folder (Y-06). A .txt
// counts only with a track's name ("01.03 - Fog.flac" and
// "01.03 - Fog.txt"), as Navidrome reads it; other text files (notes, a
// .txt whose track was renamed) are left alone, as they may be the only
// lyrics. A .lrc (or other lyrics Navidrome prefers) of the same name
// hides it, so it is spare. Folders without plain lyrics are left
// out.
func Plains(albums map[string][]model.File) map[string]model.Plain {
	out := map[string]model.Plain{}
	for folder, files := range albums {
		if p := plain(files); p != (model.Plain{}) {
			out[folder] = p
		}
	}
	return out
}

func plain(files []model.File) model.Plain {
	convert, spare := PlainFiles(files)
	return model.Plain{Convert: len(convert), Spare: len(spare)}
}

// PlainFiles are the plain lyrics of a folder, its tracks among the files:
// those that are the only file of lyrics of their track, and those hidden by
// another.
func PlainFiles(files []model.File) (convert, spare []string) {
	tracks, hidden := map[string]bool{}, map[string]bool{}
	for _, f := range files {
		ext := strings.ToLower(filepath.Ext(f.Name))
		switch {
		case LyricRank(f.Name) >= 0 && ext != plainExt:
			hidden[key(f.Name)] = true
		case !leftoverExts[ext]:
			tracks[key(f.Name)] = true // not a leftover kind: a track
		}
	}

	for _, f := range files {
		name := key(f.Name)
		if !strings.EqualFold(filepath.Ext(f.Name), plainExt) || !tracks[name] {
			continue
		}
		if hidden[name] {
			spare = append(spare, f.Name)
			continue
		}
		convert = append(convert, f.Name)
	}
	return convert, spare
}

// key is a file's name without extension as Navidrome compares it.
func key(name string) string { return wrkit.NameKey(name) }

// PlainHints proposes, for each album still in the catalogue, what to do
// with its plain lyrics.
func PlainHints(plains map[string]model.Plain, cards []model.Card) []model.Hint {
	out := make([]model.Hint, 0, len(plains))
	for _, c := range cards {
		if p, ok := plains[c.Folder]; ok {
			out = append(out, model.Hint{Kind: model.HintPlain, Card: c, Plain: p})
		}
	}
	return out
}

// IsLyric says whether a file holds lyrics, by its name: all formats that
// Navidrome reads beside a track.
func IsLyric(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	return slices.Contains(model.LyricExts, ext)
}
