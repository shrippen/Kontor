package books

import (
	"cmp"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"kontor/internal/model"
)

// Does all an original says of itself speak of its book? Which word or number
// makes it a part, a disc or a half no list tells for sure, so each must be known.
// Texts are read as words and numbers, "Fog (CD1)" is "fog", "cd", "1".
//
// Each source of the original (the title in the tags, the name of the entry) has
//   - no word the book has less often in its title, series and people, but for a
//     few harmless ones: "Fog (CD 1)" is not "Fog". A single letter of a name
//     counts only with all of the name: "Fog (A)" is not "Fog" by "A. B. Lee".
//   - numbers that one source of the book has, in its order: the title, the title
//     with its place in the series, the folder.
//
// And each number of the title is named by the original. The discs of a whole set
// are left out before.

// foldForms writes a name one way, "fuenf" for "fünf", and a "/" as a word, as
// in "CD 1/3".
var foldForms = strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss", "/", " of ")

// spelledNumbers are the numbers in words, up to twelve, and in roman letters.
var spelledNumbers = func() map[string]string {
	out := map[string]string{}
	for _, words := range [][]string{
		{"one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten", "eleven", "twelve"},
		{"eins", "zwei", "drei", "vier", "fuenf", "sechs", "sieben", "acht", "neun", "zehn", "elf", "zwoelf"},
		romans[1:],
	} {
		for i, word := range words {
			out[word] = strconv.Itoa(i + 1)
		}
	}
	return out
}()

// harmlessWords may stand in any source: they name no part of a book.
var harmlessWords = wordsOf("band bd folge vol volume book buch nr no episode fall ungekürzt unabridged " +
	"hörbuch audiobook hörspiel reihe series und and von by")

// wordOrNumber parts a text, "cd1" is two. A number is all of "1.5" or "1-3",
// and one letter behind it: "7b" is not "7".
var wordOrNumber = regexp.MustCompile(`\p{N}+(?:[.,+\-–]\p{N}+)*(?:\p{L}\b)?|\p{L}+`)

// wordsOf are the words and numbers of a text, each number in digits.
func wordsOf(text string) []string {
	words := wordOrNumber.FindAllString(foldForms.Replace(model.AnyCaseForm(text)), -1)
	for i, word := range words {
		if number, ok := spelledNumbers[word]; ok {
			words[i] = number
		} else if isNumber(word) {
			words[i] = cmp.Or(strings.TrimLeft(word, "0"), "0")
		}
	}
	return words
}

func isNumber(word string) bool {
	return strings.IndexFunc(word, unicode.IsNumber) == 0
}

// pick are the words that are numbers, or those that are not.
func pick(words []string, numbers bool) (out []string) {
	for _, word := range words {
		if isNumber(word) == numbers {
			out = append(out, word)
		}
	}
	return out
}

// sources are those of an original: the name of its entry and the titles of its
// files.
func (s *source) sources(entry string) [][]string {
	return append([][]string{wordsOf(entry)}, withoutDiscs(s.said)...)
}

// discNames name a disc.
var discNames = []string{"cd", "disc", "disk"}

func isDisc(word string) bool { return slices.Contains(discNames, word) }

// wordAt is a word, "" outside of the list.
func wordAt(words []string, i int) string {
	if i < 0 || i >= len(words) {
		return ""
	}
	return words[i]
}

// discOf finds the disc a title names, "CD 1" or "1. Audio-CD", and behind it
// how many there are, "CD 1 of 3", or "". rest is the title without them.
func discOf(words []string) (no int, total string, rest []string, ok bool) {
	cd := slices.IndexFunc(words, isDisc)
	if cd < 0 {
		return 0, "", nil, false
	}
	from, to := cd, cd+1
	if wordAt(words, from-1) == "audio" {
		from--
	}
	number := wordAt(words, to)
	if isNumber(number) {
		to++
	} else {
		from--
		number = wordAt(words, from)
	}
	no, err := strconv.Atoi(number)
	if err != nil || no < 1 {
		return 0, "", nil, false
	}

	if word := wordAt(words, to); (word == "of" || word == "von") && isNumber(wordAt(words, to+1)) {
		total, to = words[to+1], to+2
	}
	return no, total, slices.Concat(words[:from], words[to:]), true
}

// fewestDiscs is what makes a set: one disc alone may be of more.
const fewestDiscs = 2

// withoutDiscs are the words of the titles of the files, without the discs if
// they are a whole set: every file names one of the discs 1 to n, any number of
// files a disc, the titles else alike.
func withoutDiscs(said []model.BookSaid) (titles [][]string) {
	var cut [][]string
	discs, totals, last := map[int]bool{}, map[string]bool{"": true}, 0
	for _, one := range said {
		titles = append(titles, wordsOf(one.Title))
		no, total, rest, ok := discOf(titles[len(titles)-1])
		if ok {
			discs[no], totals[total], last = true, true, max(last, no)
			cut = append(cut, rest)
		}
	}
	delete(totals, strconv.Itoa(last))
	unlike := func(rest []string) bool { return !slices.Equal(rest, cut[0]) }
	if len(cut) != len(said) || len(discs) != last || last < fewestDiscs || len(totals) != 1 || slices.ContainsFunc(cut, unlike) {
		return titles
	}
	return cut
}

// namesOf are the whole names of people, the last word also in front as in
// "Schwab, V. E.", and their longer words.
func namesOf(people []string) (whole [][]string, long []string) {
	for _, one := range people {
		words := wordsOf(one)
		for _, word := range words {
			if utf8.RuneCountInString(word) > 1 {
				long = append(long, word)
			}
		}
		if last := len(words) - 1; last > 0 {
			whole = append(whole, words, slices.Concat(words[last:], words[:last]))
		}
	}
	return whole, long
}

// without are the words with each of the names taken out.
func without(words []string, names [][]string) []string {
	for _, name := range names {
		for i := 0; i+len(name) <= len(words); i++ {
			if slices.Equal(words[i:i+len(name)], name) {
				words = slices.Concat(words[:i], words[i+len(name):])
			}
		}
	}
	return words
}

// explains says whether all an original says is of the book.
func explains(from source, card model.BookEntry) bool {
	whole, long := namesOf(slices.Concat(card.Authors, card.Narrators))
	named := []string{card.Title}
	var series model.BookSeries
	if len(card.Series) > 0 {
		series = card.Series[0]
		named = append(named, series.Name)
	}
	known := append(wordsOf(strings.Join(named, " . ")), long...)

	// The names go first: "V" of "V. E. Schwab" is no number.
	var sources [][]string
	for _, words := range from.words {
		sources = append(sources, without(words, whole))
	}

	title := pick(wordsOf(card.Title), true)
	book := [][]string{title, slices.Concat(title, pick(wordsOf(series.Part), true)), pick(wordsOf(path.Base(card.Folder)), true)}
	unknown := func(words []string) bool {
		numbers := pick(words, true)
		return !slices.ContainsFunc(book, func(of []string) bool { return inOrderIn(numbers, of) }) ||
			slices.ContainsFunc(pick(words, false), func(word string) bool {
				return !slices.Contains(harmlessWords, word) && times(words, word) > times(known, word)
			})
	}
	if slices.ContainsFunc(sources, unknown) {
		return false
	}

	return !slices.ContainsFunc(title, func(number string) bool {
		often := times(title, number)
		return !slices.ContainsFunc(sources, func(words []string) bool { return times(words, number) >= often })
	})
}

// inOrderIn says whether all of few stands in many, in the same order.
func inOrderIn(few, many []string) bool {
	for _, one := range many {
		if len(few) > 0 && few[0] == one {
			few = few[1:]
		}
	}
	return len(few) == 0
}

// times is how often a list has an entry.
func times(list []string, one string) (n int) {
	for _, other := range list {
		if other == one {
			n++
		}
	}
	return n
}
