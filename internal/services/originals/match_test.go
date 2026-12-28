package originals

import (
	"fmt"
	"path"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
)

const (
	asinFog = "B000000001"
	asinSea = "B000000002"
)

// m4bBook is a book of one m4b, "Ann Lee/Fog" by its folder.
func m4bBook(folder string, length time.Duration) shelved {
	return shelved{library: novels, card: model.BookEntry{
		Book:   model.Book{Title: path.Base(folder), Authors: []string{path.Dir(folder)}, Length: length},
		Folder: folder, Format: "m4b", Audio: 1,
	}}
}

func (b shelved) asin(asin string) shelved { b.card.ASIN = asin; return b }

// chaptered gives the book chapters as long as these, one after the other.
func (b shelved) chaptered(lengths ...time.Duration) shelved {
	var at time.Duration
	for _, length := range lengths {
		b.chapters = append(b.chapters, at)
		at += length
	}
	return b
}

// sounding is an original with audio files of these lengths.
func sounding(name string, said model.BookSaid, lengths ...time.Duration) model.Original {
	out := model.Original{Name: name}
	for i, length := range lengths {
		out.Files = append(out.Files, model.OriginalFile{File: model.File{Name: fmt.Sprintf("%02d.mp3", i+1), Size: 1}, Length: length, Said: said})
	}
	return out
}

func fog() model.BookSaid { return model.BookSaid{Title: "Fog", Authors: []string{"Ann Lee"}} }

// told says each match in one line.
func toldMatches(found []Match) (out []string) {
	for _, one := range found {
		var books []string
		for _, book := range one.Books {
			books = append(books, book.Folder)
		}
		out = append(out, strings.TrimSpace(fmt.Sprintf("%s %s %s %s", one.Name, one.Kind, one.Why, strings.Join(books, ", "))))
	}
	return out
}

const minute = time.Minute

var (
	noTags    = model.BookSaid{}
	fogParts  = []time.Duration{10 * minute, 12 * minute, 9 * minute}
	fogLength = 31 * minute

	fogM4B  = m4bBook("Ann Lee/Fog", fogLength)
	seaM4B  = m4bBook("Cy Orr/Sea", fogLength)
	mistM4B = m4bBook("Zed/Mist", fogLength) // the book under another name: only chapters or the ASIN tell it
)

var renamedChaptered = mistM4B.chaptered(fogParts...)

// seaElsewhere is another book, not as long.
var seaElsewhere = m4bBook("Cy Orr/Sea", 2*fogLength)

// lateChaptered has its first chapter two seconds in.
var lateChaptered = func() shelved {
	out := mistM4B.chaptered(fogParts...)
	out.chapters[0] = 2 * time.Second
	return out
}()

// spoiled is the book changed in one way.
func spoiled(change func(*model.BookEntry)) shelved {
	out := fogM4B
	change(&out.card)
	return out
}

// altered is an original changed in one way.
func altered(one model.Original, change func(*model.Original)) model.Original {
	change(&one)
	return one
}

// addFile adds a file that is no audio file Kontor reads.
func addFile(name string) func(*model.Original) {
	return func(o *model.Original) {
		o.Files = append(o.Files, model.OriginalFile{File: model.File{Name: name, Size: 1}})
	}
}

func markedAs(p model.OriginalProblem) func(*model.Original) {
	return func(o *model.Original) { o.Problem = p }
}

// Every trap of the plan, and the edges of the rules.
var matchCases = map[string]struct {
	originals []model.Original
	books     []shelved
	read      coverage
	want      []string
}{
	"same names and length": {[]model.Original{sounding("Buch", fog(), fogParts...)}, []shelved{fogM4B, m4bBook("Cy Orr/Sea", 2*fogLength)}, allRead,
		[]string{"Buch sure  Ann Lee/Fog"}},
	"names of the folder": {[]model.Original{sounding("Ann Lee - Fog", noTags, fogParts...)}, []shelved{fogM4B}, allRead,
		[]string{"Ann Lee - Fog sure  Ann Lee/Fog"}},
	"names of a loose file": {[]model.Original{{Name: "Ann Lee - Fog.mp3", Loose: true, Files: sounding("", noTags, fogLength).Files}}, []shelved{fogM4B}, allRead,
		[]string{"Ann Lee - Fog.mp3 sure  Ann Lee/Fog"}},
	"the folder does not overrule the tags": {[]model.Original{sounding("Ann Lee - Fog", model.BookSaid{Title: "Sea", Authors: []string{"Ann Lee"}}, fogParts...)}, []shelved{fogM4B}, allRead,
		[]string{"Ann Lee - Fog unsure noproof Ann Lee/Fog"}},
	"a title without its author": {[]model.Original{sounding("Fog", noTags, fogParts...)}, []shelved{fogM4B}, allRead,
		[]string{"Fog unsure noproof Ann Lee/Fog"}},
	"same ASIN, renamed": {[]model.Original{sounding("Buch", model.BookSaid{ASIN: asinFog}, fogParts...)}, []shelved{mistM4B.asin(asinFog)}, allRead,
		[]string{"Buch sure  Zed/Mist"}},
	"chapters on the borders, renamed": {[]model.Original{sounding("Buch", fog(), fogParts...)}, []shelved{mistM4B.chaptered(fogParts...)}, allRead,
		[]string{"Buch unsure conflict Zed/Mist"}},
	"two files tell no chapters": {[]model.Original{sounding("Buch", noTags, 15*minute, 16*minute)}, []shelved{mistM4B.chaptered(15*minute, 16*minute)}, allRead,
		[]string{"Buch unsure noproof Zed/Mist"}},
	"files all as long but the last": {[]model.Original{sounding("Buch", noTags, 5*minute, 5*minute, 5*minute, minute)}, []shelved{m4bBook("Zed/Mist", 16*minute).chaptered(5*minute, 5*minute, 5*minute, minute)}, allRead,
		[]string{"Buch unsure noproof Zed/Mist"}},
	"chapters elsewhere": {[]model.Original{sounding("Buch", noTags, fogParts...)}, []shelved{mistM4B.chaptered(12*minute, 10*minute, 9*minute)}, allRead,
		[]string{"Buch unsure noproof Zed/Mist"}},
	"chapters, but the tags name another book": {[]model.Original{sounding("Buch", fog(), fogParts...)},
		[]shelved{m4bBook("Ann Lee/Fog", 2*fogLength), mistM4B.chaptered(fogParts...)}, allRead,
		[]string{"Buch unsure conflict Zed/Mist"}},
	"another edition by its ASIN": {[]model.Original{sounding("Buch", model.BookSaid{Title: "Fog", Authors: []string{"Ann Lee"}, ASIN: asinSea}, fogParts...)},
		[]shelved{fogM4B.asin(asinFog)}, allRead,
		[]string{"Buch unsure conflict Ann Lee/Fog"}},
	"two editions, one as long": {[]model.Original{sounding("Buch", fog(), fogParts...)},
		[]shelved{fogM4B, m4bBook("Ann Lee/Fog", fogLength-20*minute)}, allRead,
		[]string{"Buch unsure namesakes Ann Lee/Fog"}},
	"two editions, told by the ASIN": {[]model.Original{sounding("Buch", model.BookSaid{Title: "Fog", Authors: []string{"Ann Lee"}, ASIN: asinFog}, fogParts...)},
		[]shelved{fogM4B.asin(asinFog), m4bBook("Ann Lee/Fog", fogLength-20*minute).asin(asinSea)}, allRead,
		[]string{"Buch sure  Ann Lee/Fog"}},
	"two editions, told by the chapters": {[]model.Original{sounding("Buch", fog(), fogParts...)},
		[]shelved{fogM4B.chaptered(fogParts...), m4bBook("Ann Lee/Fog", fogLength-20*minute)}, allRead,
		[]string{"Buch sure  Ann Lee/Fog"}},
	"a second book of that name, not one m4b": {[]model.Original{sounding("Buch", fog(), fogParts...)},
		[]shelved{fogM4B, {library: "dramas", card: model.BookEntry{Book: fogM4B.card.Book, Folder: "Ann Lee/Fog", Format: "mp3", Audio: 3}}}, allRead,
		[]string{"Buch unsure namesakes Ann Lee/Fog"}},
	"two originals of one name": {[]model.Original{sounding("Buch", fog(), fogParts...), sounding("Folge", fog(), 10*minute)}, []shelved{fogM4B}, allRead,
		[]string{"Buch unsure namesakes Ann Lee/Fog", "Folge unsure length Ann Lee/Fog"}},
	"two originals of one name, one told by the ASIN": {[]model.Original{sounding("Buch", model.BookSaid{Title: "Fog", Authors: []string{"Ann Lee"}, ASIN: asinFog}, fogParts...), sounding("Folge", fog(), 10*minute)},
		[]shelved{fogM4B.asin(asinFog)}, allRead,
		[]string{"Buch sure  Ann Lee/Fog", "Folge unsure length Ann Lee/Fog"}},
	"two editions of one length": {[]model.Original{sounding("Buch", fog(), fogParts...)}, []shelved{fogM4B, fogM4B}, allRead,
		[]string{"Buch unsure books Ann Lee/Fog, Ann Lee/Fog"}},
	"audio dramas of one length": {[]model.Original{sounding("Buch", noTags, fogParts...)}, []shelved{fogM4B, seaM4B}, allRead,
		[]string{"Buch unsure noproof Ann Lee/Fog, Cy Orr/Sea"}},
	"one original to two books": {[]model.Original{sounding("Buch", model.BookSaid{Title: "Fog", Authors: []string{"Ann Lee"}, ASIN: asinFog}, fogParts...)},
		[]shelved{fogM4B, mistM4B.asin(asinFog)}, allRead,
		[]string{"Buch unsure books Ann Lee/Fog, Zed/Mist"}},
	"two originals to one book": {[]model.Original{sounding("Buch", fog(), fogParts...), sounding("Folge", fog(), fogLength)}, []shelved{fogM4B}, allRead,
		[]string{"Buch unsure originals Ann Lee/Fog", "Folge unsure originals Ann Lee/Fog"}},
	"a second original that cannot be moved": {[]model.Original{sounding("Buch", fog(), fogParts...), altered(sounding("Folge", fog(), fogLength), markedAs(model.OriginalOdd))},
		[]shelved{fogM4B}, allRead,
		[]string{"Buch unsure originals Ann Lee/Fog", "Folge unsure odd Ann Lee/Fog"}},
	"one part of several": {[]model.Original{sounding("Fog Teil 1", model.BookSaid{Title: "Fog Teil 1", Authors: []string{"Ann Lee"}}, 10*minute)}, []shelved{fogM4B}, allRead,
		[]string{"Fog Teil 1 unsure length Ann Lee/Fog"}},
	"one disc of several": {[]model.Original{sounding("Buch", model.BookSaid{Title: "Fog (CD 1)", Authors: []string{"Ann Lee"}}, 10*minute)}, []shelved{fogM4B}, allRead,
		[]string{"Buch unsure length Ann Lee/Fog"}},
	"several books in one folder": {[]model.Original{altered(sounding("Buch", fog(), fogParts...), func(o *model.Original) { o.Files[2].Said.Title = "Sea" })},
		[]shelved{fogM4B}, allRead,
		[]string{"Buch unsure mixed Ann Lee/Fog"}},
	"several books, none known": {[]model.Original{altered(sounding("Buch", fog(), minute, minute), func(o *model.Original) { o.Files[1].Said.Authors = []string{"Bo"} })}, nil, allRead,
		[]string{"Buch unsure mixed"}},
	"several editions in one folder": {[]model.Original{altered(sounding("Buch", model.BookSaid{ASIN: asinFog}, fogParts...), func(o *model.Original) { o.Files[1].Said.ASIN = asinSea })},
		[]shelved{fogM4B.asin(asinFog)}, allRead,
		[]string{"Buch unsure mixed Ann Lee/Fog"}},
	"cover and notes left": {[]model.Original{altered(sounding("Ann Lee - Fog", noTags), addFile("cover.jpg"))}, []shelved{fogM4B}, allRead,
		[]string{"Ann Lee - Fog none noaudio"}},
	"half a copy": {[]model.Original{sounding("Buch", fog(), 10*minute)}, []shelved{fogM4B}, allRead,
		[]string{"Buch unsure length Ann Lee/Fog"}},
	"nothing known": {[]model.Original{sounding("Buch", noTags, 10*minute)}, []shelved{fogM4B}, allRead,
		[]string{"Buch none nobook"}},
	"the book was built anew, longer": {[]model.Original{sounding("Buch", fog(), fogParts...)}, []shelved{m4bBook("Ann Lee/Fog", fogLength+minute)}, allRead,
		[]string{"Buch unsure length Ann Lee/Fog"}},
	"the book is many files": {[]model.Original{sounding("Buch", fog(), fogParts...)},
		[]shelved{{library: novels, card: model.BookEntry{Book: fogM4B.card.Book, Folder: "Ann Lee/Fog", Format: "mp3", Audio: 3}}}, allRead,
		[]string{"Buch unsure nom4b Ann Lee/Fog"}},
	"the edge of the slack": {[]model.Original{sounding("Buch", fog(), fogParts...)}, []shelved{m4bBook("Ann Lee/Fog", fogLength+1300*time.Millisecond)}, allRead,
		[]string{"Buch sure  Ann Lee/Fog"}},
	"beyond the slack": {[]model.Original{sounding("Buch", fog(), fogParts...)}, []shelved{m4bBook("Ann Lee/Fog", fogLength+1301*time.Millisecond)}, allRead,
		[]string{"Buch unsure length Ann Lee/Fog"}},
	"beyond the slack, shorter": {[]model.Original{sounding("Buch", fog(), fogParts...)}, []shelved{m4bBook("Ann Lee/Fog", fogLength-1301*time.Millisecond)}, allRead,
		[]string{"Buch unsure length Ann Lee/Fog"}},
	"a length guessed": {[]model.Original{altered(sounding("Buch", fog(), fogParts...), func(o *model.Original) { o.Files[0].Estimated = true })}, []shelved{fogM4B}, allRead,
		[]string{"Buch unsure estimated Ann Lee/Fog"}},
	"a length guessed wrong": {[]model.Original{altered(sounding("Buch", fog(), 10*minute), func(o *model.Original) { o.Files[0].Estimated = true })}, []shelved{fogM4B}, allRead,
		[]string{"Buch unsure estimated Ann Lee/Fog"}},
	"a library not read": {[]model.Original{sounding("Buch", fog(), fogParts...)}, []shelved{fogM4B}, someRead,
		[]string{"Buch unsure libraries Ann Lee/Fog"}},
	"a broken file": {[]model.Original{altered(sounding("Buch", fog(), fogParts...), func(o *model.Original) { o.Files[1].Problem = "torn" })}, []shelved{fogM4B}, allRead,
		[]string{"Buch unsure broken Ann Lee/Fog"}},
	"a locked book beside": {[]model.Original{altered(sounding("Buch", fog(), fogParts...), addFile("Fog.aax"))}, []shelved{fogM4B}, allRead,
		[]string{"Buch unsure unheard Ann Lee/Fog"}},
	"an archive alone": {[]model.Original{altered(sounding("Buch", noTags), addFile("Fog.zip"))}, []shelved{fogM4B}, allRead,
		[]string{"Buch unsure unheard"}},
	"left by macOS": {[]model.Original{altered(sounding("Buch", fog(), fogParts...), addFile("._01.mp3"))}, []shelved{fogM4B}, allRead,
		[]string{"Buch sure  Ann Lee/Fog"}},
	"not all to be seen": {[]model.Original{altered(sounding("Buch", noTags), markedAs(model.OriginalShut))}, []shelved{fogM4B}, allRead,
		[]string{"Buch unsure shut"}},
	"half written by Kontor": {[]model.Original{altered(sounding("Buch", fog(), fogParts...), markedAs(model.OriginalOwn))}, []shelved{fogM4B}, allRead,
		[]string{"Buch unsure own Ann Lee/Fog"}},
	"tags name another book, with the ASIN of this": {[]model.Original{sounding("Buch", model.BookSaid{Title: "Sea", Authors: []string{"Cy Orr"}, ASIN: asinFog}, fogParts...)},
		[]shelved{fogM4B.asin(asinFog), m4bBook("Cy Orr/Sea", 2*fogLength)}, allRead,
		[]string{"Buch unsure conflict Ann Lee/Fog"}},
	"the ASIN of another book, this has none": {[]model.Original{sounding("Buch", model.BookSaid{Title: "Fog", Authors: []string{"Ann Lee"}, ASIN: asinSea}, fogParts...)},
		[]shelved{fogM4B, m4bBook("Cy Orr/Sea", 2*fogLength).asin(asinSea)}, allRead,
		[]string{"Buch unsure conflict Ann Lee/Fog"}},
	"two books of one ASIN": {[]model.Original{sounding("Buch", model.BookSaid{ASIN: asinFog}, fogParts...)},
		[]shelved{fogM4B.asin(asinFog), m4bBook("Zed/Mist", 2*fogLength).asin(asinFog)}, allRead,
		[]string{"Buch unsure conflict Ann Lee/Fog"}},
	"the folder names another book, the tags none": {[]model.Original{sounding("Cy Orr - Sea", model.BookSaid{ASIN: asinFog}, fogParts...)},
		[]shelved{fogM4B.asin(asinFog), m4bBook("Cy Orr/Sea", 2*fogLength)}, allRead,
		[]string{"Cy Orr - Sea unsure conflict Ann Lee/Fog"}},
	"tags without authors name another book": {[]model.Original{sounding("Buch", model.BookSaid{Title: "Sea"}, fogParts...)},
		[]shelved{renamedChaptered, m4bBook("Cy Orr/Sea", 2*fogLength)}, allRead,
		[]string{"Buch unsure conflict Zed/Mist"}},
	"the entry names a part": {[]model.Original{sounding("Ann Lee - Fog Teil 2", noTags, fogParts...)}, []shelved{fogM4B.chaptered(fogParts...)}, allRead,
		[]string{"Ann Lee - Fog Teil 2 unsure conflict Ann Lee/Fog"}},
	"more chapters than files": {[]model.Original{sounding("Buch", noTags, fogParts...)},
		[]shelved{mistM4B.chaptered(10*minute, 12*minute, 4*minute, 5*minute)}, allRead,
		[]string{"Buch unsure noproof Zed/Mist"}},
	"the first chapter is not at the start": {[]model.Original{sounding("Buch", noTags, fogParts...)}, []shelved{lateChaptered}, allRead,
		[]string{"Buch unsure noproof Zed/Mist"}},
	"two audio files in the book": {[]model.Original{sounding("Buch", fog(), fogParts...)}, []shelved{spoiled(func(c *model.BookEntry) { c.Audio = 2 })}, allRead,
		[]string{"Buch unsure nom4b Ann Lee/Fog"}},
	"the book is an mp3": {[]model.Original{sounding("Buch", fog(), fogParts...)}, []shelved{spoiled(func(c *model.BookEntry) { c.Format = "mp3" })}, allRead,
		[]string{"Buch unsure nom4b Ann Lee/Fog"}},
	"the book is broken": {[]model.Original{sounding("Buch", fog(), fogParts...)}, []shelved{spoiled(func(c *model.BookEntry) { c.Broken = 1 })}, allRead,
		[]string{"Buch unsure nom4b Ann Lee/Fog"}},
	"backup not read in full": {[]model.Original{sounding("Buch", fog(), fogParts...)}, []shelved{fogM4B}, partRead,
		[]string{"Buch unsure backup Ann Lee/Fog"}},
	"a file went": {[]model.Original{altered(sounding("Buch", fog(), fogParts...), markedAs(model.OriginalUnread))}, []shelved{fogM4B}, allRead,
		[]string{"Buch unsure unread Ann Lee/Fog"}},
	// Every hint at another book counts, also beside tags with a full name.
	"the title of another book, the author spelt anew": {[]model.Original{sounding("Buch", model.BookSaid{Title: "Sea", Authors: []string{"Orr, Cy"}, ASIN: asinFog}, fogParts...)},
		[]shelved{fogM4B.asin(asinFog), seaElsewhere}, allRead,
		[]string{"Buch unsure conflict Ann Lee/Fog"}},
	"the title of another book, a narrator beside the author": {[]model.Original{sounding("Buch", model.BookSaid{Title: "Sea", Authors: []string{"Cy Orr", "Hans Vor"}, ASIN: asinFog}, fogParts...)},
		[]shelved{fogM4B.asin(asinFog), seaElsewhere}, allRead,
		[]string{"Buch unsure conflict Ann Lee/Fog"}},
	"the folder names another book, the tags this one": {[]model.Original{sounding("Cy Orr - Sea", fog(), fogParts...)},
		[]shelved{fogM4B, seaElsewhere}, allRead,
		[]string{"Cy Orr - Sea unsure conflict Ann Lee/Fog"}},
	"the folder is the title of another book": {[]model.Original{sounding("Sea", model.BookSaid{ASIN: asinFog}, fogParts...)},
		[]shelved{fogM4B.asin(asinFog), seaElsewhere}, allRead,
		[]string{"Sea unsure conflict Ann Lee/Fog"}},
	"the folder names another author of the title": {[]model.Original{sounding("Cy Orr - Fog", model.BookSaid{ASIN: asinFog}, fogParts...)},
		[]shelved{fogM4B.asin(asinFog), m4bBook("Cy Orr/Fog", 2*fogLength)}, allRead,
		[]string{"Cy Orr - Fog unsure conflict Ann Lee/Fog"}},
	"the folder names another author, the tags this one": {[]model.Original{sounding("Cy Orr - Fog", fog(), fogParts...)},
		[]shelved{fogM4B.chaptered(fogParts...), m4bBook("Cy Orr/Fog", 2*fogLength)}, allRead,
		[]string{"Cy Orr - Fog unsure conflict Ann Lee/Fog"}},
	"the folder's title is that of this book too": {[]model.Original{sounding("Ann Lee - Fog", model.BookSaid{ASIN: asinFog}, fogParts...)},
		[]shelved{fogM4B.asin(asinFog), m4bBook("Cy Orr/Fog", 2*fogLength)}, allRead,
		[]string{"Ann Lee - Fog sure  Ann Lee/Fog"}},
}

func TestMatchOriginals(t *testing.T) {
	for name, c := range matchCases {
		if got := toldMatches(match(c.originals, c.books, c.read)); !slices.Equal(got, c.want) {
			t.Errorf("%s:\n got %q\nwant %q", name, got, c.want)
		}
	}
}

// The size is that of all files, and a long list of candidates is cut.
func TestMatchShown(t *testing.T) {
	var books []shelved
	for i := range 2 * shownCandidates {
		books = append(books, m4bBook(fmt.Sprintf("Bo/%02d", i), time.Hour))
	}
	got := match([]model.Original{sounding("Buch", model.BookSaid{}, 30*time.Minute, 30*time.Minute)}, books, allRead)[0]
	want := Match{Name: "Buch", Size: 2, Kind: MatchUnsure, Why: WhyNoProof}
	if len(got.Books) != shownCandidates {
		t.Errorf("%d books shown", len(got.Books))
	}
	if got.Books = nil; !reflect.DeepEqual(got, want) {
		t.Errorf("%+v, want %+v", got, want)
	}
}

// 1,000 originals against 2,000 books: comparing all with all, names taken
// apart for each pair, would take far longer than this. Audio dramas of one
// length all fit by their length, the worst case.
func TestMatchMany(t *testing.T) {
	const manyBooks, many, limit = 2000, 1000, 10 * time.Second
	for name, apart := range map[string]time.Duration{"all of other lengths": time.Minute, "all of one length": 0} {
		var books []shelved
		var originals []model.Original
		for i := range manyBooks {
			books = append(books, m4bBook(fmt.Sprintf("Author %d/Title %d", i, i), time.Hour+time.Duration(i)*apart))
		}
		for i := range many {
			said := model.BookSaid{Title: fmt.Sprintf("Title %d", i), Authors: []string{fmt.Sprintf("Author %d", i)}}
			originals = append(originals, sounding(fmt.Sprintf("%d", i), said, 30*time.Minute, 30*time.Minute+time.Duration(i)*apart))
		}

		start := time.Now()
		found := match(originals, books, allRead)
		if took := time.Since(start); took > limit {
			t.Errorf("%s: took %v", name, took)
		}
		for _, one := range found {
			if one.Kind != MatchSure {
				t.Fatalf("%s: %+v", name, one)
			}
		}
	}
}
