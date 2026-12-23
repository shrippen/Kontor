package model

import (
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
	Description string // plain text, paragraphs apart
	Cover       string // address of the picture
	Length      time.Duration
}

// BookSeries is a series and the place of a book in it.
type BookSeries struct {
	Name string
	Part string // "1", "2.5", "1-3" or ""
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
