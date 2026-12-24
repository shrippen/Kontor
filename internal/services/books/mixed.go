package books

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"kontor/internal/model"
	"kontor/internal/plan"
)

// Do the files of a folder name one book? Nobody but the owner knows whether
// two albums are two books or the chapters of one: he is asked.

// ErrMixed means the files name different books, and the owner has not said
// that they are one, or was shown something else.
var ErrMixed = errors.New("the files name different albums or authors")

// What an album name says at its end of a disc: "Fog (CD 1)", "Fog_CD2 [Whole]",
// "Fog - Disc 2 of 3".
const (
	markOpen  = `(?i)[\s\-–—:,_(\[]+(?:`
	markWords = `cd|dis[ck]`
	markEnd   = `)[ ._-]*(?:\d{1,3}|\b[ivx]+\b)(?:\s*(?:of|von|/)\s*\d{1,3})?[\s)\]]*(?:[(\[][^)\]]*[)\]]\s*)*$`
)

var discMark = regexp.MustCompile(markOpen + markWords + markEnd)

// unmarked is a title in the form to compare, without a mark at its end.
func unmarked(title string, mark *regexp.Regexp) string {
	return oneName(mark.ReplaceAllString(strings.Join(strings.Fields(title), " "), ""))
}

// writers is a list of names in the form to compare.
func writers(names []string) string {
	return oneName(strings.Join(slices.Sorted(slices.Values(names)), ";"))
}

// saidBy is what a file names.
func saidBy(track model.Track) model.BookSaid {
	book := plan.ReadBook(track.Tags)
	return model.BookSaid{Title: book.Title, Authors: book.Authors}
}

// mixed says whether files name more than one album, and more than one author.
// A disc mark, case and Unicode form aside: "Fog (CD 1)" and "fog - Disc 2" are
// one. A file that names none says nothing.
func mixed(said []model.BookSaid) (titles, authors bool) {
	seenTitles, seenAuthors := map[string]bool{}, map[string]bool{}
	for _, one := range said {
		seenTitles[unmarked(one.Title, discMark)] = true
		seenAuthors[writers(one.Authors)] = true
	}
	delete(seenTitles, "")
	delete(seenAuthors, "")
	return len(seenTitles) > 1, len(seenAuthors) > 1
}

// Mix is what the files of a folder name, if that may be several books.
type Mix struct {
	Titles, Authors bool // what differs
	Groups          []MixGroup
}

// MixGroup are the files that name the same.
type MixGroup struct {
	model.BookSaid
	Files []string
}

// mixOf is the Mix of a waiting book, nil if its files name one.
func mixOf(book model.WaitingBook) *Mix {
	if book.Problem != "" {
		return nil // it cannot be taken in anyway
	}
	var out Mix
	var said []model.BookSaid
	at := map[string]int{}
	for _, file := range book.Files[:book.Audio] {
		if file.Said == nil {
			continue
		}
		said = append(said, *file.Said)
		key := unmarked(file.Said.Title, discMark) + "\n" + writers(file.Said.Authors)
		i, known := at[key]
		if !known {
			i, at[key] = len(out.Groups), len(out.Groups)
			out.Groups = append(out.Groups, MixGroup{BookSaid: *file.Said})
		}
		out.Groups[i].Files = append(out.Groups[i].Files, file.Name)
	}
	if out.Titles, out.Authors = mixed(said); !out.Titles && !out.Authors {
		return nil
	}
	return &out
}

// Seen names what a page showed of it, so a word of the owner holds for no other.
func (m Mix) Seen() string {
	data, _ := json.Marshal(m) // plain values
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:8])
}

// heard says whether it is known what the files name: not of a book listed
// before Kontor kept that. The next pass reads it again.
func heard(book model.WaitingBook) bool {
	return !slices.ContainsFunc(book.Files[:book.Audio], func(f model.BookFile) bool { return f.Said == nil })
}

// Unasked refuses the preview of a waiting book that needs the word of the
// owner, for a caller that cannot show him what its files name.
func (s *Service) Unasked(id int64) error {
	if s.in == nil {
		return nil
	}
	waiting, err := s.in.Waiting.All()
	if err != nil {
		return err
	}
	for _, book := range waiting {
		if book.Plan == id && (!heard(book) || mixOf(book) != nil) {
			return fmt.Errorf("%w: take the book in on its page in the inbox", ErrMixed)
		}
	}
	return nil
}
