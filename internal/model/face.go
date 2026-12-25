package model

// Face is how a list shows an album or a book.
type Face struct {
	Title, By string
	Color     string // of its cover; "" without one
}
