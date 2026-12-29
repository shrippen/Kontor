package web

import (
	"strings"

	"kontor/internal/i18n"
)

// unreadySaid says why a library of audiobooks takes nothing in, its name
// before the sentence: "Romane: music folder is not there" -> "„Romane“: Ein
// Musikordner fehlt. …". The names tell where the name ends.
func unreadySaid(lang i18n.Lang, libraries []string, line string) problemText {
	for _, name := range libraries {
		why, ok := strings.CutPrefix(line, name+": ")
		if !ok {
			continue
		}
		p := plainText(lang, why)
		// Some sentences start with the name already.
		if named := i18n.T(lang, "problem.of", name); !strings.HasPrefix(p.Said, strings.TrimSpace(named)) {
			p.Said = named + " " + p.Said
		}
		p.Original = line
		return p
	}
	return plainText(lang, line)
}
