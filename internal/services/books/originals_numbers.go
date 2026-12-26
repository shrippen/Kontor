package books

import (
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"kontor/internal/model"
)

// Do the numbers of an original all speak of its book? Which of them is a part, a
// disc or a volume no list of words tells for sure, so every number counts,
// wherever it stands:
//
//	"Saga Folge 7, CD 2"  7 2  book "Saga Folge 7"  7: the 2 is unexplained
//	"2021 - Fog"          2021 book in ".../2021 - Fog", title "Fog": explained
//
// Each source of the original (the title in the tags, the name of the entry)
// must stand in one source of the book, in its order: its title, the title with
// its place in the series, its folder. Each number of the title must be named by
// the original. The discs of a whole set are no numbers.

// ordinalStems take these endings in German, "zweiter".
var (
	ordinalStems   = []string{"erst", "zweit", "dritt", "viert", "fünft", "sechst", "siebt", "acht", "neunt", "zehnt", "elft", "zwölft"}
	ordinalEndings = []string{"e", "er", "es", "en"}
)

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
	for i, roman := range romans[1:] {
		out[roman] = strconv.Itoa(i + 1)
	}
	return out
}()

// leadingZeros are those before a number: "007b" is "7b".
var leadingZeros = regexp.MustCompile(`(^|\D)0+(\d)`)

// numbersIn are the words of a text that are a number or have digits, in order.
func numbersIn(text string) (out []string) {
	words := strings.FieldsFunc(model.AnyCaseForm(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) })
	for _, word := range words {
		if number, ok := spelledNumbers[word]; ok {
			out = append(out, number)
		} else if strings.ContainsFunc(word, unicode.IsNumber) {
			out = append(out, leadingZeros.ReplaceAllString(word, "$1$2"))
		}
	}
	return out
}

// numbered are the numbers of each source of an original.
func (s *source) numbered(entry string) [][]string {
	out := [][]string{numbersIn(entry)}
	for _, title := range withoutDiscs(s.said) {
		out = append(out, numbersIn(title))
	}
	return out
}

// fewestDiscs is what makes a set: one disc alone may be of more.
const fewestDiscs = 2

// withoutDiscs are the titles of the files, without the mark of a disc if they
// are a whole set: every file names one of the discs 1 to n, any number of
// files a disc, the titles else alike.
func withoutDiscs(said []model.BookSaid) []string {
	var titles, cut []string
	discs, names, last := map[int]bool{}, map[string]bool{}, 0
	for _, one := range said {
		titles = append(titles, one.Title)
		name, no, rest := discMark.cut(one.Title)
		if disc, err := strconv.Atoi(numberOf(no)); err == nil && disc >= 1 {
			discs[disc], names[name+" "+rest], last = true, true, max(last, disc)
			cut = append(cut, name+" "+rest)
		}
	}
	if len(cut) != len(said) || len(discs) != last || last < fewestDiscs || len(names) != 1 {
		return titles
	}

	// No other number may go with the mark, "CD 7 - Fog (CD 1)".
	total := strconv.Itoa(last)
	for i, title := range titles {
		_, no, _ := discMark.cut(title)
		if !onlyLost(title, cut[i], numberOf(no), total) {
			return titles
		}
	}
	return cut
}

// numberOf is a number as written in a mark, "02" or "II".
func numberOf(no string) string {
	found := numbersIn(no)
	if len(found) != 1 {
		return ""
	}
	return found[0]
}

// onlyLost says whether cutting a title took away no other number than that of
// the disc and of how many there are, "CD 2 of 3".
func onlyLost(title, plain, disc, total string) bool {
	left := numbersIn(plain)
	for _, number := range numbersIn(title) {
		if i := slices.Index(left, number); i >= 0 {
			left = slices.Delete(left, i, i+1)
		} else if number != disc && number != total {
			return false
		}
	}
	return true
}

// sameNumbers says whether the numbers of an original and of a book agree.
func sameNumbers(from source, card model.BookEntry) bool {
	title := numbersIn(card.Title)
	var place []string
	if len(card.Series) > 0 {
		place = numbersIn(card.Series[0].Part)
	}
	book := [][]string{title, slices.Concat(title, place), numbersIn(path.Base(card.Folder))}
	for _, named := range from.numbers {
		if !slices.ContainsFunc(book, func(of []string) bool { return inOrderIn(named, of) }) {
			return false
		}
	}

	for _, number := range title {
		often := times(title, number)
		if !slices.ContainsFunc(from.numbers, func(named []string) bool { return times(named, number) >= often }) {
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
