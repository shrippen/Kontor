package lyrics

import (
	"encoding/xml"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"

	"kontor/internal/checks"
	"kontor/internal/model"
)

// lrcTag is a time or a header of an .lrc: "[00:12.00]", "<00:14.10>",
// "[ar:Ann]".
var lrcTag = regexp.MustCompile(`\[(\d+:[\d.:]*|[a-zA-Z#]+:[^\]]*)\]|<\d+:[\d.:]*>`)

// hiding splits the .txt that other files stand before: spare are those one of
// these has words for; else the .txt may be the only text, and it stays. A file
// that only says "Instrumental" has no words: its track is instrumental.
func hiding(txts []string, lyrics []model.LyricFile, tracks []model.TrackRow) (spare []string, kept []KeptFile) {
	for _, txt := range txts {
		var beside []string
		var words bool
		for _, f := range lyrics {
			if checks.LyricRank(f.Name) < 0 || strings.EqualFold(path.Ext(f.Name), model.ExtTXT) {
				continue
			}
			if _, same := checks.Sidecar(txt, []model.LyricFile{f}); !same {
				continue
			}
			beside = append(beside, f.Name)
			words = words || readable(f)
		}
		if words && !silent(txt, tracks) {
			spare = append(spare, txt)
			continue
		}
		kept = append(kept, KeptFile{Name: txt, Beside: strings.Join(beside, ", ")})
	}
	return spare, kept
}

// silent says whether the track of a file of lyrics is instrumental.
func silent(file string, tracks []model.TrackRow) bool {
	return slices.ContainsFunc(tracks, func(t model.TrackRow) bool {
		_, same := checks.Sidecar(t.Name, []model.LyricFile{{Name: file}})
		return same && t.Lyrics == model.LyricsInstrumental
	})
}

// readable says whether a file of lyrics has words a player can show.
func readable(f model.LyricFile) bool {
	switch strings.ToLower(path.Ext(f.Name)) {
	case model.ExtLRC, model.ExtELRC:
		return letters(lrcTag.ReplaceAllString(f.Text, ""))
	case model.ExtSRT:
		return slices.ContainsFunc(strings.Split(f.Text, "\n"), func(line string) bool {
			return !strings.Contains(line, "-->") && letters(line)
		})
	case model.ExtTTML:
		return ttmlWords(f.Text)
	}
	return yamlWords(f.Text)
}

func letters(text string) bool { return strings.ContainsFunc(text, unicode.IsLetter) }

// ttmlWords looks for text within a <p>, where TTML keeps its lines.
func ttmlWords(text string) bool {
	decoder := xml.NewDecoder(strings.NewReader(text))
	lines := 0 // the <p> that are open
	for {
		token, err := decoder.Token()
		if err != nil {
			return false
		}
		switch t := token.(type) {
		case xml.StartElement:
			if t.Name.Local == "p" {
				lines++
			}
		case xml.EndElement:
			if t.Name.Local == "p" {
				lines--
			}
		case xml.CharData:
			if lines > 0 && letters(string(t)) {
				return true
			}
		}
	}
}

// yamlWords looks for the words of a Lyricsfile: "lines" with times, or
// "plain".
func yamlWords(text string) bool {
	var file struct {
		Plain string
		Lines []struct{ Text string }
	}
	if err := yaml.Unmarshal([]byte(text), &file); err != nil {
		return false
	}
	words := letters(file.Plain)
	for _, line := range file.Lines {
		words = words || letters(line.Text)
	}
	return words
}
