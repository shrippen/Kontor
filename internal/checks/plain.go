package checks

import (
	"path/filepath"
	"strings"

	"golang.org/x/text/unicode/norm"

	"kontor/internal/model"
)

// plainExt is the lyrics format Navidrome reads as plain text.
const plainExt = ".txt"

// hidingExts are the lyrics Navidrome reads before a .txt of the same name
// (its default lyricspriority).
var hidingExts = map[string]bool{".ttml": true, ".yaml": true, ".yml": true, ".elrc": true, ".lrc": true, ".srt": true}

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
	tracks, hidden := map[string]bool{}, map[string]bool{}
	for _, f := range files {
		ext := strings.ToLower(filepath.Ext(f.Name))
		switch {
		case hidingExts[ext]:
			hidden[key(f.Name)] = true
		case !leftoverExts[ext]:
			tracks[key(f.Name)] = true // not a leftover kind: a track
		}
	}

	var p model.Plain
	for _, f := range files {
		name := key(f.Name)
		if !strings.EqualFold(filepath.Ext(f.Name), plainExt) || !tracks[name] {
			continue
		}
		if hidden[name] {
			p.Spare++
			continue
		}
		p.Convert++
	}
	return p
}

// key is a file's name without extension as Navidrome compares it, case
// and Unicode form aside: "01 - Café.flac" finds "01 - CAFÉ.lrc".
func key(name string) string { return strings.ToLower(norm.NFC.String(stem(name))) }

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
