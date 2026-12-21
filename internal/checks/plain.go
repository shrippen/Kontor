package checks

import (
	"path/filepath"
	"strings"

	"kontor/internal/model"
)

// plainExt is the lyrics format Navidrome reads as plain text.
const plainExt = ".txt"

// Plains counts the plain lyrics of each album folder (Y-06). A .txt
// counts when it has a track's name ("01.03 - Fog.flac" and
// "01.03 - Fog.txt"), as Navidrome reads it, or a track's place
// ("01.03 - ..."): other text files (notes) are left alone. A .lrc of the
// same name hides it in Navidrome, so it is spare. Folders without plain lyrics are left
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
	tracks, lrc := map[string]bool{}, map[string]bool{}
	for _, f := range files {
		ext := strings.ToLower(filepath.Ext(f.Name))
		switch {
		case ext == lyricExt:
			lrc[stem(f.Name)] = true
		case !leftoverExts[ext]:
			tracks[stem(f.Name)] = true // not a leftover kind: a track
		}
	}

	var p model.Plain
	for _, f := range files {
		name := stem(f.Name)
		if !strings.EqualFold(filepath.Ext(f.Name), plainExt) {
			continue
		}
		switch {
		case tracks[name] && !lrc[name]:
			p.Convert++
		case tracks[name] || place.MatchString(name):
			p.Spare++
		}
	}
	return p
}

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
