package books

import (
	"cmp"
	"path"
	"slices"
	"strings"
	"time"

	"kontor/internal/model"
)

// Which book is an original the source of? A sure answer will let the owner
// move the original to the trash, so whatever leaves a doubt is unsure.
//
//	all audio files read, and one book each ─┐
//	sum of their lengths = length of its m4b ├─ and one of ─┬─ chapters on the file borders
//	                                         │              ├─ the same ASIN
//	                                         │              └─ the same authors and title
//	only one book and only one original fit ─┘
//
// Authors and title are no proof where several books or originals have them.
//
// Books are found by ASIN, name and length, never by comparing all with all.

const (
	// lengthSlack is how far an m4b may be from the sum of its sources, with
	// fileSlack for each: an encoder pads every file it joins by some frames.
	// A shortened reading of a book is off by minutes, so this is strict.
	lengthSlack = time.Second
	fileSlack   = 100 * time.Millisecond
	// chapterFiles is the least number of files whose borders tell a book: with
	// two there is one border, which chance may hit.
	chapterFiles = 3
	// shownCandidates is how many books an unsure original names; of audio
	// dramas of one length there may be hundreds.
	shownCandidates = 10
)

// MatchKind says how sure it is which book an original belongs to.
type MatchKind string

const (
	MatchSure   MatchKind = "sure"
	MatchUnsure MatchKind = "unsure"
	MatchNone   MatchKind = "none"
)

// MatchWhy is why an original is not sure; "" for a sure one.
type MatchWhy string

const (
	WhyNoAudio   MatchWhy = "noaudio"   // none: it holds no audio file
	WhyNoBook    MatchWhy = "nobook"    // none: no book has its name or length
	WhyShut      MatchWhy = "shut"      // no right to all of it
	WhyOdd       MatchWhy = "odd"       // a link or the like lies in it
	WhyOwn       MatchWhy = "own"       // a file Kontor left half written lies in it
	WhyBroken    MatchWhy = "broken"    // an audio file cannot be read
	WhyUnheard   MatchWhy = "unheard"   // a file may hold sound Kontor cannot hear
	WhyMixed     MatchWhy = "mixed"     // its files name several books
	WhyLength    MatchWhy = "length"    // the name fits, the length does not
	WhyEstimated MatchWhy = "estimated" // its length may be a guess
	WhyNoM4B     MatchWhy = "nom4b"     // the book of that name is not one m4b
	WhyNoProof   MatchWhy = "noproof"   // the length fits, nothing else
	WhyConflict  MatchWhy = "conflict"  // its tags speak of another book or edition
	WhyBooks     MatchWhy = "books"     // several books fit
	WhyNamesakes MatchWhy = "namesakes" // authors and title alone, and others have them
	WhyOriginals MatchWhy = "originals" // several originals fit the book
	WhyLibraries MatchWhy = "libraries" // not every library is read in full
)

// Match is what is known of one original.
type Match struct {
	Name  string
	Loose bool
	Size  int64 // of all its files
	Kind  MatchKind
	Why   MatchWhy
	Books []BookAt // the one of a sure match, else those that may be meant
}

// BookAt names a book of a library.
type BookAt struct{ Library, Folder string }

// shelved is a book of a library to compare with.
type shelved struct {
	library  string
	card     model.BookEntry
	chapters []time.Duration // where they begin
}

// oneM4B says whether a book is what an original can have become.
func (b shelved) oneM4B() bool {
	return b.card.Audio == 1 && "."+b.card.Format == m4b && b.card.Broken == 0 && b.card.Length > 0
}

// coverage says whether all books of all libraries are among those compared.
type coverage int

const (
	someRead coverage = iota
	allRead
)

// unheardIn are files that may hold sound beside the audio files read: books
// that are locked, archives and downloads not finished.
var unheardIn = append([]string{".zip", ".rar", ".7z", ".tar", ".gz", ".part", ".mp4a"}, locked...)

// source is an original with what it says of its book.
type source struct {
	model.Original
	sound  []model.OriginalFile
	length time.Duration
	guess  bool             // length may be one
	said   []model.BookSaid // what its audio files name, each once
	asin   string
	name   string   // authors and title as one key, or ""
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

// index finds books without looking at all of them.
type index struct {
	all               []shelved
	keys              []bookKeys // of each of all
	asin, title, name map[string][]int
	byLength          []int // of those that are one m4b, the shortest first
}

// bookKeys is what a book is found and told by, "" for none; worked out once,
// as an original of an audio drama is compared with hundreds.
type bookKeys struct{ asin, name string }

func indexOf(books []shelved) index {
	out := index{all: books, keys: make([]bookKeys, len(books)), asin: map[string][]int{}, title: map[string][]int{}, name: map[string][]int{}}
	for i, book := range books {
		if asin := book.card.Clean().ASIN; draftASIN.MatchString(asin) {
			out.keys[i].asin = asin
			out.asin[asin] = append(out.asin[asin], i)
		}
		if title := titleKey(book.card.Title); title != "" {
			out.title[title] = append(out.title[title], i)
		}
		if key := nameKey(book.card.Title, book.card.Authors); key != "" {
			out.keys[i].name = key
			out.name[key] = append(out.name[key], i)
		}
		if book.oneM4B() {
			out.byLength = append(out.byLength, i)
		}
	}
	slices.SortStableFunc(out.byLength, func(a, b int) int { return cmp.Compare(books[a].card.Length, books[b].card.Length) })
	return out
}

// slack is how far a length or border may be off after this many files.
func slack(files int) time.Duration { return lengthSlack + time.Duration(files)*fileSlack }

// fitting are the m4b books as long as the original.
func (x index) fitting(from source) (out []int) {
	if from.length <= 0 {
		return nil
	}
	off := slack(len(from.sound))
	start, _ := slices.BinarySearchFunc(x.byLength, from.length-off, func(i int, length time.Duration) int {
		return cmp.Compare(x.all[i].card.Length, length)
	})
	for _, i := range x.byLength[start:] {
		if x.all[i].card.Length > from.length+off {
			break
		}
		out = append(out, i)
	}
	return out
}

// named are the books that have the ASIN or a title of the original.
func (x index) named(from source) (out []int) {
	found := slices.Clone(x.asin[from.asin])
	for _, title := range from.titles {
		if title != "" {
			found = append(found, x.title[title]...)
		}
	}
	for _, i := range found {
		if !slices.Contains(out, i) {
			out = append(out, i)
		}
	}
	return out
}

// bordered says whether the chapters of a book begin where the files of the
// original do. Files all as long as each other tell nothing: many CD rips are
// cut every five minutes.
func bordered(from source, book shelved) bool {
	files := len(from.sound)
	if files < chapterFiles || len(book.chapters) != files || book.chapters[0] > lengthSlack {
		return false
	}
	var at, shortest, longest time.Duration
	for i := 1; i < files; i++ {
		length := from.sound[i-1].Length
		at += length
		if (book.chapters[i] - at).Abs() > slack(i) {
			return false
		}
		if i == 1 || length < shortest {
			shortest = length
		}
		longest = max(longest, length)
	}
	return longest-shortest > lengthSlack
}

// proof is what tells beside the length that an original is that of a book.
type proof struct{ asin, name, chapters bool }

func (x index) proof(from source, i int) proof {
	keys := x.keys[i]
	return proof{
		asin:     keys.asin != "" && keys.asin == from.asin,
		name:     keys.name != "" && keys.name == from.name,
		chapters: bordered(from, x.all[i]),
	}
}

// judged is a Match on the way, with the books that have length and proof.
type judged struct {
	Match
	proven []int
	byName string // the key of authors and title, if nothing else proves it
}

// match assigns every original to the books.
func match(originals []model.Original, books []shelved, all coverage) []Match {
	x := indexOf(books)
	found := make([]judged, len(originals))
	claims := map[int]int{}   // how many originals have length and proof for a book
	names := map[string]int{} // how many have these authors and title
	for i, one := range originals {
		from := sumUp(one)
		names[from.name]++
		found[i] = x.judge(from, all)
		for _, book := range found[i].proven {
			claims[book]++
		}
	}

	out := make([]Match, len(found))
	for i, one := range found {
		switch {
		case one.Kind != MatchSure:
		case claims[one.proven[0]] > 1:
			one.Kind, one.Why = MatchUnsure, WhyOriginals
		case one.byName != "" && names[one.byName] > 1:
			one.Kind, one.Why = MatchUnsure, WhyNamesakes
		}
		out[i] = one.Match
	}
	return out
}

// judge is match of one original, not knowing of the others.
func (x index) judge(from source, all coverage) judged {
	out := judged{Match: Match{Name: from.Name, Loose: from.Loose, Kind: MatchUnsure}}
	for _, file := range from.Files {
		out.Size += file.Size
	}
	fits, named := x.fitting(from), x.named(from)
	for _, i := range fits {
		if x.proof(from, i) != (proof{}) {
			out.proven = append(out.proven, i)
		}
	}

	out.Why = unfit(from)
	switch {
	case out.Why == WhyNoAudio:
		out.Kind = MatchNone
		return out
	case out.Why != "":
	case len(out.proven) > 1:
		out.Why = WhyBooks
	case len(out.proven) == 1:
		out.Why = x.doubt(from, out.proven[0], all)
	case len(named) > 0:
		out.Why = x.unproven(from, named, fits)
	case len(fits) > 0:
		out.Why = WhyNoProof
	default:
		out.Kind, out.Why = MatchNone, WhyNoBook
	}
	if out.Why == "" {
		out.Kind = MatchSure
		if x.nameOnly(from, out.proven[0]) {
			out.byName = from.name
		}
	}

	shown := out.proven
	if len(shown) == 0 {
		shown = named
	}
	if len(shown) == 0 {
		shown = fits
	}
	for _, i := range shown[:min(len(shown), shownCandidates)] {
		out.Books = append(out.Books, BookAt{Library: x.all[i].library, Folder: x.all[i].card.Folder})
	}
	return out
}

// unfit is what keeps an original from being sure whatever the books are.
func unfit(from source) MatchWhy {
	switch from.Problem {
	case model.OriginalShut:
		return WhyShut
	case model.OriginalOdd:
		return WhyOdd
	case model.OriginalOwn:
		return WhyOwn
	}
	unheard := slices.ContainsFunc(from.Files, func(f model.OriginalFile) bool {
		return !hidden(f.File) && slices.Contains(unheardIn, strings.ToLower(path.Ext(f.Name)))
	})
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

// nameOnly says whether authors and title are all that proves a book.
func (x index) nameOnly(from source, i int) bool {
	found := x.proof(from, i)
	return !found.asin && !found.chapters
}

// doubt is why the one book with length and proof is not sure after all, or "".
func (x index) doubt(from source, i int, all coverage) MatchWhy {
	found := x.proof(from, i)
	edition := x.keys[i].asin
	other := draftASIN.MatchString(from.asin) && edition != "" && from.asin != edition
	// By its chapters alone, while the tags name another book of the shelf.
	elsewhere := !found.asin && !found.name && (len(x.asin[from.asin]) > 0 || len(x.name[from.name]) > 0)
	switch {
	case other || elsewhere:
		return WhyConflict
	case x.nameOnly(from, i) && len(x.name[from.name]) > 1:
		return WhyNamesakes
	case from.guess:
		return WhyEstimated
	case all != allRead:
		return WhyLibraries
	}
	return ""
}

// unproven is why none of the books of that name is proven.
func (x index) unproven(from source, named, fits []int) MatchWhy {
	for _, i := range named {
		if slices.Contains(fits, i) {
			return WhyNoProof
		}
	}
	off := slack(len(from.sound))
	loose := slices.ContainsFunc(named, func(i int) bool {
		book := x.all[i]
		return !book.oneM4B() && (book.card.Length-from.length).Abs() <= off
	})
	switch {
	case loose:
		return WhyNoM4B
	case from.guess:
		return WhyEstimated
	}
	return WhyLength
}
