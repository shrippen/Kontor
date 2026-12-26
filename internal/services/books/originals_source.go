package books

import (
	"cmp"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"kontor/internal/model"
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
	if hidden(file) {
		return file.Size <= appleDouble
	}
	ext := path.Ext(name)
	return slices.Contains(systemFiles, name) || model.PictureExts[ext] || slices.Contains(harmlessExts, ext)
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
	folder string   // the key the name of the entry gives, if the tags give none
	title  string   // as the tags name it
	parts  []string // the parts and discs it names, see numbersOf
	titles []string // keys to find candidates by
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

	s.title = title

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

	if parted && nameKey(title, authors) == "" {
		s.folder = nameKey(after, []string{before})
	}
	s.parts = s.partsNamed(entry)

	// What the tags name goes before: the folder does not overrule them.
	if parted && len(authors) == 0 && (title == "" || nameKey(title, []string{before}) == nameKey(after, []string{before})) {
		title, authors = after, []string{before}
	}
	s.name = nameKey(title, authors)
}

// nameKey is what the same authors and title share, the disc aside, or "".
func nameKey(title string, authors []string) string {
	name, _, rest := discMark.cut(title)
	who := writers(authors)
	if name == "" || who == "" {
		return ""
	}
	return name + "\n" + rest + "\n" + who
}

// titleKey is a title to find a book by, its part aside: "Fog Teil 2" may be
// "Fog". It finds candidates only and makes nothing sure.
func titleKey(title string) string {
	name, _, _ := partMark.cut(title)
	return name
}

// partsNamed are the parts and discs the original names, by its tags and the
// name of its entry. All discs of a set, "CD 1" to "CD 3", name none.
func (s *source) partsNamed(entry string) []string {
	var titles []string
	for _, said := range s.said {
		titles = append(titles, said.Title)
	}
	tagged := numbersOf(titles, "")
	for i := 1; len(tagged) > 1 && slices.Contains(tagged, strconv.Itoa(i)); i++ {
		if i == len(tagged) {
			tagged = nil
		}
	}
	out := append(tagged, numbersOf(nil, entry)...)
	slices.Sort(out)
	return slices.Compact(out)
}

// numbersOf are the parts and discs titles and the name of a folder name, each
// once. A title that names one in words, "Part Two", stands for itself.
func numbersOf(titles []string, folder string) (out []string) {
	for _, name := range append(slices.Clone(titles), folder) {
		_, no, _ := partMark.cut(name)
		if number, err := strconv.Atoi(no); err == nil {
			no = strconv.Itoa(number) // "01" is 1
		}
		if no == "" && slices.Contains(titles, name) && partWord.MatchString(name) {
			no = oneName(name)
		}
		if no != "" {
			out = append(out, strings.ToLower(no))
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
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
	titles, authors := mixed(from.said)
	other := slices.ContainsFunc(from.said, func(s model.BookSaid) bool { return s.ASIN != "" && s.ASIN != from.asin })
	return titles || authors || other
}
