package model

// What a book on the shelf may need (G-07), named apart from the hints about
// albums.
const (
	BookHintFiles    HintKind = "book.files"    // several audio files, or one that is no m4b
	BookHintSeveral  HintKind = "book.several"  // an m4b beside other audio files: the inbox refuses it
	BookHintBroken   HintKind = "book.broken"   // files to be joined, but one is unreadable: the inbox refuses it
	BookHintNested   HintKind = "book.nested"   // its folder is not its own alone
	BookHintHolds    HintKind = "book.holds"    // it lies right, but another lies in its folder
	BookHintName     HintKind = "book.name"     // files to be joined, but a name is not UTF-8
	BookHintOccupied HintKind = "book.occupied" // files to be joined, but the folder it belongs into is another's
	BookHintFolder   HintKind = "book.folder"   // the path rules want another folder
	BookHintNoPath   HintKind = "book.nopath"   // its tags lack what the path rules need
	BookHintASIN     HintKind = "book.asin"     // no ASIN
	BookHintCover    HintKind = "book.cover"    // no cover
	BookHintDesc     HintKind = "book.desc"     // desc.txt is not in UTF-8
)

// BookHintKinds are all kinds, in the order the page shows them.
var BookHintKinds = []HintKind{BookHintNested, BookHintHolds, BookHintFiles, BookHintOccupied, BookHintSeveral, BookHintBroken, BookHintName, BookHintFolder, BookHintNoPath, BookHintASIN, BookHintCover, BookHintDesc}

// BookHint is one thing a book needs.
type BookHint struct {
	Kind  HintKind
	Book  BookEntry
	Want  string // the folder the rules want, for BookHintFolder
	Taken bool   // it is another's, or in or above one of another
}
