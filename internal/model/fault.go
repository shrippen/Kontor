package model

import "errors"

// Kind is what an error says to whoever asked, so that a page can answer it
// without knowing the error. An error without a kind is Kontor's own trouble.
type Kind int

const (
	// KindNone is that of an error without a kind.
	KindNone Kind = iota
	// KindNotFound means what was asked for is not there.
	KindNotFound
	// KindBadInput means what was given cannot be used.
	KindBadInput
	// KindUnavailable means it does not work now.
	KindUnavailable
)

// ErrReadOnly means nothing is changed now: the read-only switch is on.
var ErrReadOnly = Unavailable("changing is off")

type fault struct {
	kind Kind
	text string
}

func (f *fault) Error() string { return f.text }

// NotFound makes an error of KindNotFound. Like errors.New, each is its own.
func NotFound(text string) error { return &fault{KindNotFound, text} }

// BadInput makes an error of KindBadInput.
func BadInput(text string) error { return &fault{KindBadInput, text} }

// Unavailable makes an error of KindUnavailable.
func Unavailable(text string) error { return &fault{KindUnavailable, text} }

// KindOf is the kind of err, wrapped or not; of several the first.
func KindOf(err error) Kind {
	if f, ok := errors.AsType[*fault](err); ok {
		return f.kind
	}
	return KindNone
}
