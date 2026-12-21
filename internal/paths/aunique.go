package paths

import (
	"strings"

	"kontor/internal/model"
)

// Defaults of %aunique, as in beets.
const (
	auniqueKeys    = "albumartist album"
	auniqueDisam   = "albumtype year label catalognum albumdisambig releasegroupdisambig"
	auniqueBracket = "[]"
	// idLength is how much of the release ID tells albums apart when no
	// field does; beets takes its own row number there.
	idLength = 8
)

// Catalogue holds the fields of every album, so %aunique can tell albums
// of the same name apart (S-06).
type Catalogue struct {
	albums map[string]values              // by folder
	groups map[string]map[string][]string // keys → key values → folders
}

// NewCatalogue returns an empty catalogue.
func NewCatalogue() *Catalogue {
	return &Catalogue{albums: map[string]values{}, groups: map[string]map[string][]string{}}
}

// Add takes in the album in folder, from the tags of one of its tracks.
func (c *Catalogue) Add(folder string, tags model.Tags) {
	c.albums[folder] = read(tags)
	clear(c.groups)
}

// like returns the albums whose keys have the values have has: those in
// the catalogue but self, and have.
func (c *Catalogue) like(keys []string, have values, self string) []values {
	spec := strings.Join(keys, " ")
	groups, ok := c.groups[spec]
	if !ok {
		groups = map[string][]string{}
		for folder, v := range c.albums {
			id := keyOf(keys, v)
			groups[id] = append(groups[id], folder)
		}
		c.groups[spec] = groups
	}

	out := []values{have}
	for _, folder := range groups[keyOf(keys, have)] {
		if folder != self {
			out = append(out, c.albums[folder])
		}
	}
	return out
}

func keyOf(keys []string, v values) string {
	parts := make([]string, len(keys))
	for i, key := range keys {
		parts[i] = v[key]
	}
	return strings.Join(parts, "\x00")
}

// aunique is %aunique{keys,disambiguators,brackets}: nothing for an album
// alone with its keys; else the first disambiguator whose values differ
// for all albums of the group, e.g. " [2005]".
func aunique(args []string, s scope) string {
	if s.among == nil {
		return ""
	}
	keys := strings.Fields(argOr(args, 0, auniqueKeys))
	disam := strings.Fields(argOr(args, 1, auniqueDisam))
	group := s.among.like(keys, s.have, s.self)
	if len(group) < 2 {
		return ""
	}

	for _, field := range disam {
		if !distinct(group, field) {
			continue
		}
		if s.have[field] == "" {
			return ""
		}
		return bracketed(s.have[field], argOr(args, 2, auniqueBracket))
	}
	id := s.have["mb_albumid"]
	return bracketed(id[:min(idLength, len(id))], argOr(args, 2, auniqueBracket))
}

func argOr(args []string, i int, fallback string) string {
	if i < len(args) && strings.TrimSpace(args[i]) != "" {
		return args[i]
	}
	return fallback
}

func distinct(group []values, field string) bool {
	seen := map[string]bool{}
	for _, v := range group {
		if seen[v[field]] {
			return false
		}
		seen[v[field]] = true
	}
	return true
}

// bracketed is " [text]"; brackets other than two characters add none.
func bracketed(text, brackets string) string {
	if text == "" {
		return ""
	}
	r := []rune(brackets)
	if len(r) != 2 {
		return " " + text
	}
	return " " + string(r[0]) + text + string(r[1])
}
