package model

import (
	"cmp"
	"reflect"
	"regexp"
	"slices"
	"time"
)

// Book is what a service knows of an audiobook (G-02).
type Book struct {
	ASIN        string
	Title       string
	Subtitle    string
	Authors     []string
	Narrators   []string
	Series      []BookSeries // the main one first
	Date        string       // "2021-05-24", when Audible put it on sale; the recording may be older
	Publisher   string
	Language    string // "german", as Audible names it
	Genres      []string
	ISBN        string
	Description string      // plain text, paragraphs apart
	Cover       string      // address of the picture; of a waiting book: the sum of the one taken from a service
	CoverBy     BookService `json:",omitempty"` // whose offer a waiting book's Cover is from
	Length      time.Duration
}

// AudibleShops are the countries with a shop of Audible, each with books of
// its own. AudibleShop is the one asked unless kontor.yaml names another.
var AudibleShops = []string{"au", "ca", AudibleShop, "es", "fr", "in", "it", "jp", "uk", "us"}

const AudibleShop = "de"

// BookService is who a search or an offer is from (G-03).
type BookService string

const (
	FromAudible     BookService = "" // also what was stored before there were two
	FromMusicBrainz BookService = "musicbrainz"
)

// Name is what the service calls itself.
func (s BookService) Name() string {
	if s == FromMusicBrainz {
		return "MusicBrainz"
	}
	return "Audible"
}

// Covers is where the covers of the service's offers come from.
func (s BookService) Covers() string {
	if s == FromMusicBrainz {
		return "Cover Art Archive"
	}
	return s.Name()
}

// BookSearch is what a service found for an author and a title.
type BookSearch struct {
	Service       BookService `json:",omitempty"`
	Author, Title string
	Books         []BookHit // the best first
}

// BookHit is a book a search found (G-03), and what tells a release of
// MusicBrainz from others of the same book.
type BookHit struct {
	Book
	ID      string // of the release; "" at Audible, where the ASIN names it
	Country string // "DE"
	Format  string // "CD + CD"
	Tracks  int
}

// Key is what the book is asked for with.
func (h BookHit) Key() string { return cmp.Or(h.ID, h.ASIN) }

// BookChapters are chapters, and the length of the sound they are for.
type BookChapters struct {
	Service  BookService `json:",omitempty"`
	Chapters []Chapter
	Length   time.Duration
}

// BookOffer is what a service says of one book. Its Cover is the sum of the
// picture Kontor has loaded; a reason says why something is not there.
type BookOffer struct {
	Book
	Service    BookService   `json:",omitempty"`
	ID         string        `json:",omitempty"` // as BookHit.ID
	Chapters   *BookChapters // nil: the service has none, or nothing is joined
	NoCover    string
	NoChapters string
}

// Key is what the book was asked for with.
func (o BookOffer) Key() string { return cmp.Or(o.ID, o.ASIN) }

// BookSeries is a series and the place of a book in it.
type BookSeries struct {
	Name string
	Part string // "1", "2.5", "1-3" or ""
}

// Files with texts audiobookshelf reads beside the sound of a book.
const (
	BookDesc   = "desc.txt"   // its description
	BookReader = "reader.txt" // who reads it
)

// BookEntry is a book in the catalogue: a folder of its library. Lists leave
// out Description, Chapters and Files.
type BookEntry struct {
	Book
	Folder string
	// AuthorFrom and TitleFrom are "" in a catalogue older than they are.
	AuthorFrom, TitleFrom BookSource

	Format   string // the extension of its audio files, "m4b"; CodecMixed if they differ
	Audio    int    // audio files
	Broken   int    // of them, those that cannot be read
	Color    string // of the cover; "" without one
	Thumb    []byte // the small cover; never read back with the rest
	Chapters []Chapter
	// Unchaptered means nobody looked for chapters: the program is missing.
	Unchaptered bool
	// DescOther means its desc.txt is not in UTF-8.
	DescOther bool
	// Said is what the audio files name that could be read, each book once: more than one
	// is a folder of several, or tags that differ. nil in a catalogue older than it is.
	// Of a waiting book each of the Files has its own.
	Said []BookSaid `json:"-"`
	// SeriesUnclear means its files speak of several series or parts, so
	// neither can be changed.
	SeriesUnclear bool `json:"-"`
	// Again means something could not be read; the next scan tries again.
	Again bool
	Files []BookFile
	// CoverFrom is the file the cover was taken from: a picture, or an audio
	// file that holds it. The catalogue does not keep it.
	CoverFrom string
	// Hidden are the files no book is made of: those in hidden folders, and
	// what macOS leaves. Only a book of the inbox names them.
	Hidden []string
	// Flaw is what keeps a book of the inbox from being read, or "".
	Flaw string
}

// BookSource is where a scan has the author or the title of a book from.
type BookSource string

const (
	FromTags   BookSource = "tags"
	FromFolder BookSource = "folder" // the tags have none: a guess, or nothing
)

// Tagged is the book without what was only guessed from its folder.
func (b BookEntry) Tagged() Book {
	out := b.Book
	if b.AuthorFrom == FromFolder {
		out.Authors = nil
	}
	if b.TitleFrom == FromFolder {
		out.Title = ""
	}
	return out
}

// BookFile is a file of a book, "CD1/01.mp3".
type BookFile struct {
	File
	Problem string // why it cannot be read, or ""
	// Said is what an audio file names. Only a book of the inbox keeps it.
	Said *BookSaid `json:",omitempty"`
}

// BookSaid is the book a file names in its tags.
type BookSaid struct {
	Title   string
	Authors []string
	ASIN    string `json:",omitempty"`
}

// PeopleSep stands between the names of several people in one tag of a book:
// audiobookshelf takes "Ann, Bob" for one person called Bob Ann.
const PeopleSep = "; "

// role is what Audible appends to the name of a person: "Ken Liu - translator",
// "Yôko Miyamoto — Translator". "Jean-Paul" has none.
var role = regexp.MustCompile(` [-–—] .*$`)

// BookAuthors leaves out of the authors Audible names those with a role. If
// all have one, as with a collection and its editor, they stay without it: a
// book needs an author.
func BookAuthors(names []string) []string {
	var authors, others []string
	for _, name := range names {
		bare := role.ReplaceAllString(name, "")
		if bare == name {
			authors = append(authors, name)
		} else if !slices.Contains(others, bare) {
			others = append(others, bare)
		}
	}
	if len(authors) > 0 {
		return authors
	}
	return others
}

// BookProblem is why a folder of the inbox cannot become one book.
type BookProblem string

const (
	BookLoose   BookProblem = "loose"   // its files lie in the folder of the library itself
	BookSeveral BookProblem = "several" // a finished m4b beside other audio files
	BookBroken  BookProblem = "broken"  // an audio file cannot be read
	BookName    BookProblem = "name"    // Flaw, its folder or one in it, is no UTF-8
	BookUnread  BookProblem = "unread"  // not all of its folder can be read: Flaw
)

// WaitingBook is an audiobook in the inbox. Folder is that of the inbox; the
// first Audio of its Files are its audio files, in the order they are heard.
type WaitingBook struct {
	BookEntry
	Library string // where it goes
	Problem BookProblem
	Draft   *Book  // what the owner entered; nil: nothing
	Work    string // the folder of RootWork its files are joined in, or ""
	Plan    int64  // the change of its preview, or 0

	Search *BookSearch   // the last search; nil: none
	Offer  *BookOffer    // what a service says of the book the owner chose; nil: nothing, or settled
	Taken  *Book         // the offer the owner took fields from last; its Cover lists every sum seen there, refused ones too, apart by spaces
	Chosen *BookChapters // those of a service the owner took; nil: its own
	Auto   *BookAuto     // what taking it in by itself came to; nil: nothing yet

	Gone time.Time // its folder was first not found then, and it is on no list; zero: it is there
}

// BookAuto is what is known of a waiting book that may be taken in by itself.
type BookAuto struct {
	Held BookHeld // why it waits, as last told
	Flaw string   // more of that, or ""

	// Owner says that the owner has begun with it. It stays so until the book
	// is taken in or long gone, whatever came of it and whichever files come.
	Owner bool
	// Of is the ASIN the book had when it was begun or known to be taken in before; "":
	// not known. With another ASIN it is another book that came into its folder.
	Of string

	// The last question to Audible, for the length. It holds for any files.
	ASIN, Shop string
	Asked      time.Time
	Failures   int           // questions without an answer since the last with one
	Miss       BookHeld      // why the last had none; "": not known
	Length     time.Duration // as Audible has it; 0: no such book or no length there

	Try BookTry
}

// BookTry is the last try to take a book in that failed.
type BookTry struct {
	End   BookHeld  // "" for none
	Flaw  string    // the error
	Files string    // those it was for: with others it counts no more
	Fails int       // in a row
	Frays int       // in a row that a file seemed to lack more than its last moment
	Again time.Time // it is tried again then; zero: not with these files
	Stop  time.Time // no other book is taken in until then; zero: the fault is its own
	Stops int       // full disks in a row, of whichever books
}

// MarkedBook tells of a book that Kontor takes in by itself no more, whatever folder it
// lies in: an ASIN its files name, or a file that names none. A Name "/<ASIN>" beside no
// ASIN is a bar (services/books/marks.go).
type MarkedBook struct {
	ASIN string
	Name string // of the file, without the folders; "" beside an ASIN, as Size 0
	Size int64
	Why  BookHeld  // HeldOwner or HeldTried; of a bar HeldTwin too
	Seen time.Time // about when it last was in the inbox
}

// BookHeld is why a book of the inbox is not taken in by itself; "" for nothing.
type BookHeld string

const (
	HeldShown   BookHeld = "shown"      // the page says it anyway
	HeldOwner   BookHeld = "owner"      // the owner has begun with it
	HeldUnread  BookHeld = "unread"     // not all of it could be read yet
	HeldTried   BookHeld = "tried"      // it was taken in before
	HeldFolders BookHeld = "folders"    // its audio files do not all lie as those of one book
	HeldASIN    BookHeld = "asin"       // a file names no ASIN
	HeldASINs   BookHeld = "asins"      // they name several, or what is none
	HeldTags    BookHeld = "tags"       // the tags do not surely tell where it goes
	HeldTwin    BookHeld = "twin"       // the libraries or the inbox may have it already
	HeldLibrary BookHeld = "library"    // folders of a library cannot be read: it may lie there
	HeldScan    BookHeld = "scan"       // a library is not read since it changed: the same
	HeldCare    BookHeld = "care"       // a file there cannot be read just now: the same
	HeldName    BookHeld = "carename"   // one there has a name that is not UTF-8: the same
	HeldAuthor  BookHeld = "careauthor" // of one there nobody knows who wrote it: the same
	HeldAsk     BookHeld = "ask"        // Audible is still to be asked
	HeldAway    BookHeld = "away"       // Audible did not answer; it is asked again, as after the next two
	HeldBusy    BookHeld = "busy"       // it wants fewer questions
	HeldAnswer  BookHeld = "answer"     // its answer is not about this book, or cannot be read
	HeldUnknown BookHeld = "unknown"    // Audible does not know the ASIN, or no length
	HeldLength  BookHeld = "length"     // it is longer or shorter there
	HeldNext    BookHeld = "next"       // nothing: it is sure, and its turn comes
	HeldMoving  BookHeld = "moving"     // its files still change
	HeldPlace   BookHeld = "place"      // its folder in the library is taken; it is looked at again
	HeldRetry   BookHeld = "retry"      // it failed, see Flaw, and is tried again
	HeldFailed  BookHeld = "failed"     // it failed for good
)

// Wanted is the book as it shall be taken in, in its clean form: what its files
// say stands in the database as they have it.
func (w WaitingBook) Wanted() Book {
	if w.Draft != nil {
		return w.Draft.Clean()
	}
	return w.Book.Clean()
}

// SamePreview says whether a preview of w is one of other too: what is taken
// in, with the files the same.
func (w WaitingBook) SamePreview(other WaitingBook) bool {
	return reflect.DeepEqual(w.Wanted(), other.Wanted()) && reflect.DeepEqual(w.Chosen, other.Chosen) &&
		slices.Equal(w.Chapters, other.Chapters) && w.Length == other.Length && w.CoverFrom == other.CoverFrom
}
