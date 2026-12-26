package books

import (
	"cmp"
	"path"
	"regexp"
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
	folder string   // the key of authors and title the name of the entry gives
	parts  []string // the parts, discs and volumes it names, see numbersOf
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

// partsNamed are the parts, discs and volumes the original names, by its tags
// and the name of its entry. All discs of a set, "CD 1" to "CD 3", name none.
func (s *source) partsNamed(entry string) []string {
	var titles []string
	for _, said := range s.said {
		titles = append(titles, said.Title)
	}
	tagged := numbersOf(volumeMarking, titles, "")
	for i := 1; len(tagged) > 1 && slices.Contains(tagged, strconv.Itoa(i)); i++ {
		if i == len(tagged) {
			tagged = nil
		}
	}
	return together(tagged, numbersOf(volumeMarking, nil, entry))
}

// samePart says whether an original and a book name the same parts and
// volumes. The volume in the folder of a book, "Band 2 - 2021 - Fog", is how
// Kontor files it: an original need not name it, but may not name another.
func samePart(from source, card model.BookEntry) bool {
	titles, folder := []string{card.Title}, path.Base(card.Folder)
	unfiled := together(numbersOf(volumeMarking, titles, ""), numbersOf(partMarking, nil, folder))
	return slices.Equal(from.parts, unfiled) || slices.Equal(from.parts, numbersOf(volumeMarking, titles, folder))
}

// together is both lists, each entry once.
func together(a, b []string) []string {
	out := append(slices.Clone(a), b...)
	slices.Sort(out)
	return slices.Compact(out)
}

// marking is how a kind of number is found: with a number, or by its word.
type marking struct {
	mark mark
	word *regexp.Regexp
}

// volumeWords are for a volume of a series, besides those of a part.
const volumeWords = partWords + `|folge|band|volume|vol\.?|episode|buch|book|#`

var (
	partMarking   = marking{mark: partMark, word: partWord}
	volumeMarking = marking{mark: markOf(volumeWords), word: regexp.MustCompile(`(?i)(?:^|\P{L})(?:` + volumeWords + `)(?:\P{L}|$)`)}
)

// numbersOf are the numbers titles and the name of a folder name, each once.
func numbersOf(by marking, titles []string, folder string) (out []string) {
	for _, title := range titles {
		out = append(out, by.numberIn(title, asTitle))
	}
	out = append(out, by.numberIn(folder, asFolder))
	out = slices.DeleteFunc(out, func(number string) bool { return number == "" })
	slices.Sort(out)
	return slices.Compact(out)
}

// naming is what a text is: a title may name a part in words, "Part Two".
type naming int

const (
	asTitle naming = iota
	asFolder
)

// numberIn is all a name says of its place, "2/1" for "Saga Band 1 Teil 2". A
// title that says more than can be read as a number stands for itself.
func (m marking) numberIn(name string, kind naming) string {
	var out []string
	for {
		no, rest := m.mark.strip(name)
		if no == "" {
			break
		}
		if number, err := strconv.Atoi(no); err == nil {
			no = strconv.Itoa(number) // "01" is 1
		}
		out, name = append(out, strings.ToLower(no)), rest
	}
	if kind == asTitle && m.word.MatchString(name) {
		out = append(out, oneName(name))
	}
	return strings.Join(out, "/")
}

// strip takes one number off a name, "" if it has none.
func (m mark) strip(name string) (no, rest string) {
	if found := m.last.FindStringSubmatch(name); found != nil {
		return found[1] + found[2], strings.TrimSuffix(name, found[0])
	}
	if found := m.first.FindStringSubmatch(name); found != nil {
		return found[1] + found[2], strings.TrimPrefix(name, found[0])
	}
	return "", name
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
