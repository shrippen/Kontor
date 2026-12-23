package model

import "time"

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
