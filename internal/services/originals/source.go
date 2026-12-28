package originals

import (
	"cmp"
	"path"
	"slices"
	"strings"
	"time"

	"kontor/internal/model"
	"kontor/internal/services/books"
)

// What an original says of itself, and whether all of it is known.

// harmlessExts are those of the files that may lie beside the sound of a book. Any other
// file may be sound Kontor cannot hear, as a second book in an archive, so
// what is not listed leaves an original unsure.
var harmlessExts = []string{
	".bmp", ".gif", ".tif", ".tiff", // besides model.PictureExts
	".txt", ".nfo", ".pdf", ".cue", ".m3u", ".m3u8", ".pls", ".log", ".sfv", ".md5", ".url", ".ini", ".db",
}

// appleDouble is the most "._name" of macOS has; a larger file of that name is
// something else.
const appleDouble = 64 << 10

// harmless says whether a file that is no audio file is known to be harmless.
func harmless(file model.File) bool {
	name := strings.ToLower(path.Base(file.Name))
	if books.Hidden(file) {
		return file.Size <= appleDouble
	}
	ext := path.Ext(name)
	return books.SystemFile(name) || model.PictureExts[ext] || slices.Contains(harmlessExts, ext)
}

// source is an original with what it says of its book.
type source struct {
	model.Original
	sound  []model.OriginalFile
	length time.Duration
	guess  bool             // length may be one
	said   []model.BookSaid // what its audio files name, each once
	asin   string
	name   string   // authors and title as one key, or ""
	folder string   // the key of authors and title the name of the entry gives
	titles []string // keys to find candidates by
	// words are those of its sources, which must be of the book, see explains.
	words [][]string
}

// sumUp sums an original up.
func sumUp(one model.Original) source {
	out := source{Original: one}
	for _, file := range one.Files {
		if !isSound(file.File) {
			continue
		}
		out.sound = append(out.sound, file)
		out.length += file.Length
		out.guess = out.guess || file.Estimated
		out.said = append(out.said, file.Said)
		out.asin = cmp.Or(out.asin, file.Said.ASIN)
	}
	out.claim()
	return out
}

// claim takes authors and title from the tags, and where they lack one from the
// name of the entry, "Ann Lee - Fog".
func (s *source) claim() {
	var title string
	var authors []string
	for _, said := range s.said {
		title = cmp.Or(title, said.Title)
		if len(authors) == 0 {
			authors = said.Authors
		}
	}

	entry := s.Name
	if s.Loose {
		entry = strings.TrimSuffix(entry, path.Ext(entry))
	}
	s.titles = []string{titleKey(entry)}
	if title != "" {
		s.titles = append(s.titles, titleKey(title))
	}
	before, after, parted := strings.Cut(entry, " - ")
	if parted {
		s.titles = append(s.titles, titleKey(after))
	}

	if parted {
		s.folder = nameKey(after, []string{before})
	}
	s.words = s.sources(entry)

	// What the tags name goes before: the folder does not overrule them.
	if parted && len(authors) == 0 && (title == "" || nameKey(title, []string{before}) == nameKey(after, []string{before})) {
		title, authors = after, []string{before}
	}
	s.name = nameKey(title, authors)
}

// nameKey is what the same authors and title share, the disc aside, or "".
func nameKey(title string, authors []string) string {
	name, _, rest := books.CutDisc(title)
	who := books.Writers(authors)
	if name == "" || who == "" {
		return ""
	}
	return name + "\n" + rest + "\n" + who
}

// titleKey is a title to find a book by, its part aside: "Fog Teil 2" may be
// "Fog". It finds candidates only and makes nothing sure.
func titleKey(title string) string {
	name, _, _ := books.CutPart(title)
	return name
}

// unfit is what keeps an original from being sure whatever the books are.
func unfit(from source) MatchWhy {
	switch from.Problem {
	case model.OriginalUnread:
		return WhyUnread
	case model.OriginalShut:
		return WhyShut
	case model.OriginalOdd:
		return WhyOdd
	case model.OriginalOwn:
		return WhyOwn
	}
	unheard := slices.ContainsFunc(from.Files, func(f model.OriginalFile) bool { return !isSound(f.File) && !harmless(f.File) })
	switch {
	case unheard:
		return WhyUnheard
	case len(from.sound) == 0:
		return WhyNoAudio
	case slices.ContainsFunc(from.sound, func(f model.OriginalFile) bool { return f.Problem != "" || f.Length <= 0 }):
		return WhyBroken
	case severalIn(from):
		return WhyMixed
	}
	return ""
}

// severalIn says whether the files name different books.
func severalIn(from source) bool {
	titles, authors := books.Mixed(from.said)
	other := slices.ContainsFunc(from.said, func(s model.BookSaid) bool { return s.ASIN != "" && s.ASIN != from.asin })
	return titles || authors || other
}
