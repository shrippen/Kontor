package books

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/testkit"
)

// Invented names; those of a test are drawn from them.
var (
	firstNames = strings.Fields("Ada Ben Cleo Dora Emil Finn Greta Hugo Ida Jonas Klara Levi Mara Nils Olga Paul Rosa Sven Tilda Uwe")
	lastNames  = strings.Fields("Adler Brandt Cramer Dorn Ebert Falk Gruber Hansen Imhof Jäger Krüger Lorenz Möller Neumann Ortmann Peters Quandt Richter Sommer Thiele Ulrich Vogel Wagner Zander Böhm Conrad Dietz Engel Fuchs Geiger")
	nameEnds   = strings.Fields("er mann stein berg feld hoff bach meier sen ke ing low ow au dorf")
	nouns      = strings.Fields("Nebel Hafen Turm Garten Winter Brücke Spiegel Insel Mühle Laterne Kompass Schatten Orkan Archiv Bahnhof Kreide Zirkel Falter Kessel Anker")
	places     = strings.Fields("Norden Süden Osten Westen Wald Moor Tal Gebirge Dorf Sund Watt Bruch Forst Hang Grund")
)

// authors is how many authors there are: five books each in a library of 3000.
const authors = 600

type story struct{ title, author, asin string }

func invent(draw *rand.Rand, number int) story {
	pick := func(from []string) string { return from[draw.IntN(len(from))] }
	who := draw.IntN(authors)
	last := who % (len(lastNames) * len(nameEnds)) // some share it
	author := firstNames[who*7%len(firstNames)] + " " + lastNames[last%len(lastNames)] + nameEnds[last/len(lastNames)]
	return story{fmt.Sprintf("%s im %s %d", pick(nouns), pick(places), number), author, fmt.Sprintf("B%09d", number)}
}

func (s story) tags(more ...string) model.Tags {
	out := model.Tags{"ALBUM": {s.title}, "ARTIST": {s.author}, "ASIN": {s.asin}}
	for i := 0; i < len(more); i += 2 {
		out[more[i]] = []string{more[i+1]}
	}
	maps.DeleteFunc(out, func(_ string, values []string) bool { return values[0] == "" })
	return out
}

// laid are the files of a book by their places, with their tags; nil: no sound.
type laid map[string]model.Tags

const untagged = "TITLE" // the one tag of a file that names no book

// clearWays are how a book of a library usually lies there.
var clearWays = map[string]func(story) laid{
	"m4b": func(s story) laid { return laid{s.author + "/" + s.title + "/x.m4b": s.tags()} },
	"mp3 by chapter": func(s story) laid {
		return laid{s.author + "/" + s.title + "/1.mp3": s.tags("TITLE", "Aufbruch"), s.author + "/" + s.title + "/2.mp3": s.tags("TITLE", "Heimkehr")}
	},
	"discs": func(s story) laid {
		return laid{s.author + "/" + s.title + "/CD1/1.mp3": s.tags("ALBUM", s.title+" (CD 1)"), s.author + "/" + s.title + "/CD2/1.mp3": s.tags("ALBUM", s.title+" (CD 2)")}
	},
	"m4b beside mp3": func(s story) laid {
		return laid{s.author + "/" + s.title + "/x.m4b": s.tags(), s.author + "/" + s.title + "/1.mp3": s.tags("TITLE", "Aufbruch")}
	},
	"one ASIN, albums by chapter": func(s story) laid {
		return laid{s.author + "/x" + s.asin + "/1.mp3": s.tags("ALBUM", "Aufbruch"), s.author + "/x" + s.asin + "/2.mp3": s.tags("ALBUM", "Heimkehr")}
	},
}

// unclearWays are those that leave open which book it is.
var unclearWays = map[string]func(story) laid{
	"no ASIN": func(s story) laid {
		return laid{s.author + "/" + s.title + "/x.m4b": s.tags("ASIN", "", "ALBUM", s.title+". Roman")}
	},
	"an ISBN": func(s story) laid {
		return laid{s.author + "/" + s.title + "/x.m4b": s.tags("ASIN", "9783161484100", "ALBUM", s.title+". Roman")}
	},
	"damaged":  func(s story) laid { return laid{s.author + "/2020 - " + s.title + " {Eva}/x.m4b": nil} },
	"nameless": func(s story) laid { return laid{s.author + "/" + s.title + "/x.mp3": {untagged: {"1"}}} },
	"half damaged": func(s story) laid {
		return laid{s.author + "/x" + s.asin + "/1.mp3": nil, s.author + "/x" + s.asin + "/2.mp3": s.tags("ASIN", "")}
	},
	"albums by chapter": func(s story) laid {
		return laid{s.author + "/x" + s.asin + "/1.mp3": s.tags("ALBUM", "Aufbruch", "ASIN", ""), s.author + "/x" + s.asin + "/2.mp3": s.tags("ALBUM", "Heimkehr", "ASIN", "")}
	},
	"in a heap":          func(s story) laid { return laid{"Alle/" + s.asin + ".mp3": s.tags()} }, // with others
	"locked":             func(s story) laid { return laid{s.author + "/2020 - " + s.title + "/x.aax": nil} },
	"under a genre":      func(s story) laid { return laid{"Krimis/" + s.author + "/" + s.asin + "/x.m4b": nil} },
	"damaged, no author": func(s story) laid { return laid{"Krimis/2020 - " + s.title + "/x.m4b": nil} },
	"heap, no ASIN":      func(s story) laid { return laid{"Alle/" + s.asin + ".m4a": s.tags("ASIN", "")} },
}

// blockingWays are those that say nothing at all.
var blockingWays = map[string]func(story) laid{
	"Latin-1":             func(s story) laid { return laid{s.author + "/\xdcbung/x.m4b": s.tags()} },
	"nameless, no folder": func(s story) laid { return laid{"y" + s.asin + "/x.m4b": {untagged: {"1"}}} },
	"damaged, no folder":  func(s story) laid { return laid{"z" + s.asin + "/x.mp3": nil} },
}

func kinds(all map[string]func(story) laid) []string { return slices.Sorted(maps.Keys(all)) }

func (l laid) write(t *testing.T, root string) {
	t.Helper()
	for name, tags := range l {
		if tags == nil {
			write(t, filepath.Join(root, name), "no sound "+name)
			continue
		}
		testkit.Audio(t, filepath.Join(root, name), tags)
	}
}

// Whatever lies in the library and in the inbox, and whichever of it is gone for a while:
// no book gets into the library a second time, or while it is the owner's, and no file is
// lost.
func TestAutoNeverTwice(t *testing.T) {
	// In these a book the owner began with is gone for a while and would else be taken in:
	// 80, 81, 198 and 289 have it come back under another name.
	begun := []uint64{75, 78, 80, 81, 198, 289}
	cases := seeds(360, 60, begun...)
	var took, waits atomic.Int32
	t.Run("cases", func(t *testing.T) {
		for _, seed := range cases { // each its own test: its files go as soon as it ends
			t.Run(strconv.FormatUint(seed, 10), func(t *testing.T) {
				t.Parallel()
				taken, left := mixedCase(t, seed)
				took.Add(int32(taken))
				waits.Add(int32(left))
			})
		}
	})
	t.Logf("%d taken in, %d wait", took.Load(), waits.Load())
	// Else the test says nothing.
	if took.Load() < int32(len(cases)/2) || waits.Load() < int32(len(cases)) {
		t.Error("the cases prove little")
	}
}

// turn is the way whose turn it is.
func turn(seed uint64) (string, map[string]func(story) laid) {
	for _, all := range []map[string]func(story) laid{clearWays, unclearWays, blockingWays} {
		if seed < uint64(len(all)) {
			return kinds(all)[seed], all
		}
		seed -= uint64(len(all))
	}
	return turn(seed)
}

func mixedCase(t *testing.T, seed uint64) (took, waits int) {
	t.Helper()
	draw := rand.New(rand.NewPCG(125, seed))
	w := newIntake(t)
	answers := &shop{same: true, book: audibleFog}
	answers.book.Length = time.Minute
	w.serve(t, answers)

	there := w.mixedShelf(t, draw, seed)
	for i := range 3 {
		one := invent(draw, 100+i)
		for copies := range 1 + draw.IntN(5)/4 {
			testkit.Audio(t, w.path(fmt.Sprintf("auto/Audiobooks/%s %d/1.mp3", one.title, copies)), one.tags())
		}
	}

	before := w.allFiles(t)
	w.scanned(t)
	chance := rand.New(rand.NewPCG(173, seed))
	begun := w.begins(t, chance)
	for had := -1; had < w.taken(t); { // one gets in with each look, until none does
		had = w.taken(t)
		w.vanishes(t, chance)
		w.watched(t)
		w.scanned(t)
	}
	after := w.allFiles(t)
	for sum, n := range before {
		if after[sum] < n {
			t.Errorf("a file is lost")
		}
	}

	changes, err := w.changes[novels].List(20)
	must(t, err)
	for _, change := range changes {
		if change.State != model.StateApplied {
			continue
		}
		took++
		cards, err := w.shelves[novels].Books.Get(change.Folder)
		must(t, err)
		if way, twice := there[cards.ASIN]; twice {
			t.Errorf("%s came in twice: %s, there as %q", cards.ASIN, change.Folder, way)
		}
		there[cards.ASIN] = "taken in"
	}
	left, err := w.Arrivals()
	must(t, err)
	if his := func(a Arrival) bool { return a.Draft != nil && a.Draft.Date == begunYear }; begun != "" && !slices.ContainsFunc(left, his) {
		t.Errorf("%s was the owner's", begun)
	}
	return took, len(left)
}

// begunYear is what the owner enters.
const begunYear = "1999"

// begins has the owner begin with one of the books, in every other case.
func (w intake) begins(t *testing.T, chance *rand.Rand) (folder string) {
	t.Helper()
	w.pass(t)
	all, err := w.Arrivals()
	must(t, err)
	if len(all) == 0 || chance.IntN(2) == 0 {
		return ""
	}
	folder = all[chance.IntN(len(all))].Folder
	must(t, w.Save(folder, Edits{FieldYear: begunYear}))
	return folder
}

// vanishes hides a book, or all, for a look or two, in one of three cases. A book may come
// back under another name.
func (w intake) vanishes(t *testing.T, chance *rand.Rand) {
	t.Helper()
	if chance.IntN(3) > 0 {
		return
	}
	folders := []string{hides["its library"], hides["the inbox"]}
	all, err := w.Arrivals()
	must(t, err)
	for _, one := range all {
		folders = append(folders, one.Folder)
	}
	folder := folders[chance.IntN(len(folders))]
	show := w.hide(t, folder)
	for range 1 + chance.IntN(2) {
		w.watched(t)
	}
	show()
	if slices.Contains(folders[2:], folder) && chance.IntN(2) == 0 {
		must(t, os.Rename(w.path(folder), w.path(folder+" neu")))
	}
}

// mixedShelf fills the library, and has some of its books lie in the inbox too. It
// returns by ASIN how each lies in the library.
func (w intake) mixedShelf(t *testing.T, draw *rand.Rand, seed uint64) map[string]string {
	t.Helper()
	there := map[string]string{}
	for i := range 6 {
		one, all := invent(draw, i), clearWays
		if chance := draw.IntN(20); chance == 0 {
			all = blockingWays
		} else if chance < 3 {
			all = unclearWays
		}
		way := kinds(all)[draw.IntN(len(all))]
		if i == 0 { // each way in turn, and the same in the inbox
			way, all = turn(seed)
		}
		all[way](one).write(t, w.library())
		there[one.asin] = way
		if i == 0 || draw.IntN(3) == 0 { // the same in the inbox, any way it can come
			from := []string{"m4b", "mp3 by chapter"}[draw.IntN(2)]
			for name, tags := range clearWays[from](one) {
				testkit.Audio(t, w.path("auto/Audiobooks/"+one.asin+"/"+path.Base(name)), tags)
			}
		}
	}
	return there
}

// taken counts the books that got in.
func (w intake) taken(t *testing.T) int {
	t.Helper()
	changes, err := w.changes[novels].List(20)
	must(t, err)
	return len(changes)
}

// allFiles counts all files of the inbox, the library and the trash by their content.
func (w intake) allFiles(t *testing.T) map[string]int {
	t.Helper()
	out := map[string]int{}
	for _, root := range []model.Root{model.RootInbox, model.RootLibrary, model.RootTrash} {
		for _, sum := range w.tree(t, novels, root) {
			out[sum]++
		}
	}
	return out
}

// In a large library as they are, most books hold nothing back.
//
//	of 100: 45 m4b, 25 mp3 by chapter, 8 on discs, 4 m4b beside mp3, 12 without ASIN,
//	2 with another number, 1 damaged, 1 nameless, 2 with albums by chapter
func TestAutoLargeLibrary(t *testing.T) {
	const books, wanted = 3000, 200
	shares := []struct {
		way string
		of  int
	}{{"m4b", 45}, {"mp3 by chapter", 25}, {"discs", 8}, {"m4b beside mp3", 4}, {"no ASIN", 12}, {"an ISBN", 2}, {"damaged", 1}, {"nameless", 1}, {"albums by chapter", 2}}
	w := newIntake(t)
	lib, draw := w.shelves[novels], rand.New(rand.NewPCG(125, 0))
	unclearly := 0
	var cards []model.BookEntry
	for i := range books {
		at, share := i%100, 0
		for at >= shares[share].of {
			at, share = at-shares[share].of, share+1
		}
		way := clearWays[shares[share].way]
		if way == nil {
			way = unclearWays[shares[share].way]
			unclearly++
		}
		card := cardOf(t, w, way(invent(draw, i)))
		if card.Broken > 0 {
			must(t, lib.Books.Put(card)) // only these are looked up
		}
		cards = append(cards, card)
	}

	r := round{s: w.Service, have: map[string]int{}}
	start := time.Now()
	must(t, r.add(lib, cards))
	if len(r.unclear) != unclearly || len(r.blocks) != 0 {
		t.Errorf("of %d books %d are unclear, want %d; %v", len(cards), len(r.unclear), unclearly, r.blocks)
	}
	held := 0
	for i := range wanted {
		one := invent(draw, books+i)
		if r.alike(model.WaitingBook{BookEntry: model.BookEntry{Book: model.Book{Title: one.title, Authors: []string{one.author}, ASIN: one.asin}}}) != "" {
			held++
		}
	}
	t.Logf("%d %% clear, %d %% unclear; of new books %d %% wait; a look takes %v", 100-unclearly*100/books, unclearly*100/books, held*100/wanted, time.Since(start))
	if held > wanted/2 {
		t.Errorf("%d of %d new books wait", held, wanted)
	}
}

// cardOf is what a scan makes of the files. Only damaged ones have to lie there.
func cardOf(t *testing.T, w intake, book laid) model.BookEntry {
	t.Helper()
	var found model.Folder
	for _, name := range slices.Sorted(maps.Keys(book)) {
		track := model.Track{Place: model.Place{Root: model.RootLibrary, Rel: name}, Tags: book[name]}
		if book[name] == nil {
			track.Problem = "invalid file"
			laid{name: nil}.write(t, w.library())
		}
		found.Tracks = append(found.Tracks, track)
	}
	folder := path.Dir(found.Tracks[0].Place.Rel)
	if IsDisc(path.Base(folder)) {
		folder = path.Dir(folder)
	}
	found.Place = model.Place{Root: model.RootLibrary, Rel: folder}
	return described(found)
}
