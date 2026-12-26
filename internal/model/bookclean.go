package model

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// fullDate is a date that begins with its year.
var fullDate = regexp.MustCompile(`^(\d{4})\D`)

// lineEnds has the blanks nobody sees before a line break.
var lineEnds = regexp.MustCompile(`[^\S\n]+\n`)

// unixEnds is made once, as a page cleans thousands of books.
var unixEnds = strings.NewReplacer("\r\n", "\n", "\r", "\n")

// numbered finds the part in a name such as "Fog Saga #2.5".
var numbered = regexp.MustCompile(`^(.*\S)\s*#\s*(\d\S*)$`)

// SplitSeries parts "Fog Saga #2" into its name and number, "" without one.
func SplitSeries(text string) (name, number string) {
	if found := numbered.FindStringSubmatch(text); found != nil {
		return found[1], found[2]
	}
	return text, ""
}

// Clean is the one form of a book Kontor shows, compares, plans and sends:
//
//	title " Fog  at\tsea" ─► "Fog at sea"    ASIN "b000000001" ─► "B000000001"
//	names "Ann;  Bob"     ─► Ann, Bob        year "2001-02-03" ─► "2001"
//
// Each field is one line of valid UTF-8 without control signs, the description
// has line ends of one kind. Only the main series counts: a book has one. A
// number in its name is its part, unless there is another: that stays to be seen.
func (b Book) Clean() Book {
	b.Title, b.Subtitle, b.Language, b.Date = OneLine(b.Title), OneLine(b.Subtitle), OneLine(b.Language), OneLine(b.Date)
	b.ASIN = strings.ToUpper(OneLine(b.ASIN))
	if found := fullDate.FindStringSubmatch(b.Date); found != nil {
		b.Date = found[1]
	}
	b.Authors, b.Narrators = cleanPeople(b.Authors), cleanPeople(b.Narrators)

	var series BookSeries
	if len(b.Series) > 0 {
		// In a tag a semicolon would begin the next series.
		series = BookSeries{Name: OneLine(strings.ReplaceAll(b.Series[0].Name, ";", ",")), Part: OneLine(b.Series[0].Part)}
	}
	if name, number := SplitSeries(series.Name); number != "" && (series.Part == "" || series.Part == number) {
		series = BookSeries{Name: name, Part: number}
	}
	b.Series = nil
	if series != (BookSeries{}) {
		b.Series = []BookSeries{series}
	}

	text := unixEnds.Replace(strings.ToValidUTF8(b.Description, bad))
	text = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return ' '
		}
		return r
	}, text)
	b.Description = strings.TrimSpace(lineEnds.ReplaceAllString(text, "\n"))
	return b
}

// bad stands for bytes that are no UTF-8, as in the database.
const bad = "\ufffd"

// OneLine is a text as an input shows it: single blanks, no control signs.
func OneLine(text string) string {
	return strings.Join(strings.FieldsFunc(strings.ToValidUTF8(text, bad), blank), " ")
}

// blank is what words are parted by: spaces, and control signs with them.
func blank(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }

// The joiners and the vowel separator show nothing themselves, but Persian,
// Hindi and Mongolian words and many an emoji are written with them.
const nonJoiner, wordJoiner, vowelSeparator = '\u200c', '\u200d', '\u180e'

// Tags after a black flag name whose flag it is, as England's.
const blackFlag, firstTag, lastTag = '\U0001f3f4', '\U000e0020', '\U000e007f'

// Visible is a foreign text in valid UTF-8 without the format signs (Cf):
// zero-width spaces, soft hyphens, marks of direction. They make two titles
// that look alike differ. The Arabic number signs are of the same kind but are
// seen. A text with nothing to see is "".
func Visible(text string) string {
	seen, flag := false, false
	out := strings.Map(func(r rune) rune {
		tag := flag && r >= firstTag && r <= lastTag
		flag = r == blackFlag || tag && r != lastTag
		joins := r == nonJoiner || r == wordJoiner || r == vowelSeparator || tag
		if unicode.Is(unicode.Cf, r) && !joins && !unicode.Is(unicode.Prepended_Concatenation_Mark, r) {
			return -1
		}
		seen = seen || !joins && !blank(r)
		return r
	}, strings.ToValidUTF8(text, ""))
	if !seen {
		return ""
	}
	return out
}

// Shorten is the first "most" characters of a text.
func Shorten(text string, most int) string {
	runes := []rune(text)
	return string(runes[:min(len(runes), most)])
}

// cleanPeople parts names at the semicolon, as in a field, and names nobody twice.
func cleanPeople(names []string) []string {
	var out []string
	for _, all := range names {
		for name := range strings.SplitSeq(all, ";") {
			if name = OneLine(name); name != "" && !slices.Contains(out, name) {
				out = append(out, name)
			}
		}
	}
	return out
}
