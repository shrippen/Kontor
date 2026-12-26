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

// Do the numbers of an original all speak of its book? Texts are read as words
// and numbers, whatever stands between them: "Fog (CD1)" is "fog", "cd", "1".
//
// Each source of the original (the title in the tags, the name of the entry)
// must have its numbers in one source of the book, in its order: its title, the
// title with its place in the series, its folder. Each number of the title must
// be named by the original.
//
// The title of the book explains a number. Its place in the series and its
// folder do only if all that stands beside the number is known, so that no CD,
// cassette or half passes for the volume, however it is written:
//
//	"Fog 2", "Band 2"          known: nothing, a word of the book, "Band"
//	"Fog (CD 2)", "2. Hälfte"  unknown: "cd", "hälfte"
//
// The discs of a whole set are left out before.

// ordinalStems take these endings in German, "zweiter".
var (
	ordinalStems   = []string{"erst", "zweit", "dritt", "viert", "fünft", "sechst", "siebt", "acht", "neunt", "zehnt", "elft", "zwölft"}
	ordinalEndings = []string{"e", "er", "es", "en"}
)

// seventhStem is the second stem of 7, "siebenter".
const seventhStem, seventh = "siebent", "7"

// spelledNumbers are the numbers in words, ordinals too, up to twelve.
var spelledNumbers = func() map[string]string {
	out := map[string]string{}
	for _, words := range [][]string{
		{"one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten", "eleven", "twelve"},
		{"first", "second", "third", "fourth", "fifth", "sixth", "seventh", "eighth", "ninth", "tenth", "eleventh", "twelfth"},
		{"eins", "zwei", "drei", "vier", "fünf", "sechs", "sieben", "acht", "neun", "zehn", "elf", "zwölf"},
	} {
		for i, word := range words {
			out[word] = strconv.Itoa(i + 1)
		}
	}
	for i, stem := range ordinalStems {
		for _, ending := range ordinalEndings {
			out[stem+ending] = strconv.Itoa(i + 1)
		}
	}
	for _, ending := range ordinalEndings {
		out[seventhStem+ending] = seventh
	}
	for i, roman := range romans[1:] {
		out[roman] = strconv.Itoa(i + 1)
	}
	return out
}()

var (
	// bandWords name the place of a book in its series.
	bandWords = []string{"band", "bd", "folge", "vol", "volume", "book", "buch", "nr", "no", "episode", "fall"}
	// fullWords say that a book is whole, or one to hear.
	fullWords = []string{"ungekürzt", "unabridged", "hörbuch", "audiobook"}
	// partNames are unknown beside a number even if the book has them in its
	// name, as are the words for a disc.
	partNames = []string{"teil", "part", "pt"}
)

// wordOrNumber parts a text: "cd1" is two. Letters behind digits come along, see
// wordsOf.
var wordOrNumber = regexp.MustCompile(`\p{N}+\p{L}*|\p{L}+`)

// wordsOf are the words and numbers of a text, each number in digits. One letter
// behind a number belongs to it, "7b" is not "7"; more are a word, "2nd".
func wordsOf(text string) []string {
	var words []string
	for _, word := range wordOrNumber.FindAllString(model.AnyCaseForm(text), -1) {
		letters := strings.TrimLeftFunc(word, unicode.IsNumber)
		if letters != word && utf8.RuneCountInString(letters) > 1 {
			words = append(words, strings.TrimSuffix(word, letters), letters)
			continue
		}
		words = append(words, word)
	}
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
	first, _ := utf8.DecodeRuneInString(word)
	return unicode.IsNumber(first)
}

// isDisc is a word for a disc, "cd" or "audiocd".
func isDisc(word string) bool {
	return strings.HasSuffix(word, "cd") || strings.HasSuffix(word, "disc") || strings.HasSuffix(word, "disk")
}

// fillers say nothing beside a number: "CD Nr. 1" is a CD.
var fillers = []string{"nr", "no"}

// wordBy is the word before (-1) or behind (1) one, past some, and where it
// stands; "" if there is none.
func wordBy(words []string, i, step int, past ...string) (int, string) {
	for i += step; i >= 0 && i < len(words); i += step {
		if !slices.Contains(past, words[i]) {
			return i, words[i]
		}
	}
	return i, ""
}

// numbersIn are the numbers among words, in order.
func numbersIn(words []string) (out []string) {
	for _, word := range words {
		if isNumber(word) {
			out = append(out, word)
		}
	}
	return out
}

// discsIn are the numbers with a word for a disc beside them.
func discsIn(words []string) (out []string) {
	for i, word := range words {
		_, before := wordBy(words, i, -1, "nr", "no", "audio")
		_, after := wordBy(words, i, 1, "audio")
		if isNumber(word) && (isDisc(before) || isDisc(after)) {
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

// discOf finds the one disc a title names, "CD 1" or "1. CD", and behind it how
// many there are, "" if it does not say. rest is the title without them.
func discOf(words []string) (no int, total string, rest []string, ok bool) {
	from := slices.IndexFunc(words, isDisc)
	if from < 0 || slices.ContainsFunc(words[from+1:], isDisc) {
		return 0, "", nil, false
	}
	to := from + 1
	at, number := wordBy(words, from, 1, fillers...)
	if isNumber(number) {
		to = at + 1
	} else {
		from, number = wordBy(words, from, -1, "audio")
	}
	if i, after := wordBy(words, to-1, 1, "of", "von"); isNumber(after) {
		total, rest = after, words[i+1:]
	} else {
		rest = words[to:]
	}
	no, err := strconv.Atoi(number)
	return no, total, slices.Concat(words[:from], rest), err == nil && no >= 1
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

// volumeFit is what a book says of numbers.
type volumeFit struct {
	title []string   // the words of its title
	book  [][]string // the numbers of each of its sources
	known []string   // words that may stand beside a number
}

func fitOf(card model.BookEntry) volumeFit {
	out := volumeFit{title: wordsOf(card.Title), known: slices.Concat(bandWords, fullWords)}
	var series model.BookSeries
	if len(card.Series) > 0 {
		series = card.Series[0]
	}
	named := slices.Concat(out.title, wordsOf(series.Name), wordsOf(strings.Join(card.Authors, " ")))
	out.known = append(out.known, slices.DeleteFunc(named, func(w string) bool { return isDisc(w) || slices.Contains(partNames, w) })...)
	title := numbersIn(out.title)
	out.book = [][]string{title, slices.Concat(title, numbersIn(wordsOf(series.Part))), numbersIn(wordsOf(path.Base(card.Folder)))}
	return out
}

// explains says whether the numbers of one source of an original are those of
// the book.
func (f volumeFit) explains(words []string) bool {
	numbers := numbersIn(words)
	if !slices.ContainsFunc(f.book, func(of []string) bool { return inOrderIn(numbers, of) }) {
		return false
	}

	for i, word := range words {
		titled := times(numbers, word) <= times(f.book[0], word) && times(discsIn(words), word) <= times(discsIn(f.title), word)
		if isNumber(word) && !titled && !(f.harmless(words, i, -1) && f.harmless(words, i, 1)) {
			return false
		}
	}
	return true
}

// harmless says whether what stands beside a number leaves it the volume.
func (f volumeFit) harmless(words []string, i, step int) bool {
	_, word := wordBy(words, i, step, fillers...)
	return word == "" || isNumber(word) || slices.Contains(f.known, word)
}

// sameNumbers says whether the numbers of an original and of a book agree.
func sameNumbers(from source, card model.BookEntry) bool {
	fit := fitOf(card)
	if slices.ContainsFunc(from.words, func(words []string) bool { return !fit.explains(words) }) {
		return false
	}

	for _, number := range fit.book[0] {
		often := times(fit.book[0], number)
		if !slices.ContainsFunc(from.words, func(words []string) bool { return times(numbersIn(words), number) >= often }) {
			return false
		}
	}
	return true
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
