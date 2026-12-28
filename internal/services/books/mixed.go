package books

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path"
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

// mark is what a title says of a disc or a part, at its end or, by some programs,
// first:
//
//	Fog (CD 1)   Fog_CD2 [Whole]   Fog (Disc 2 of 3, Whole)   Fog, 1. CD   CD1 - Fog   CD 1
type mark struct{ last, first *regexp.Regexp }

// discWords are for a disc: one book may have many. partWords may also be for books
// of their own, so they count only where that is safe.
const (
	discWords = `cd|dis[ck]`
	partWords = discWords + `|teil|part|pt\.?`
)

var discMark, partMark = markOf(discWords), markOf(partWords)

func markOf(words string) mark {
	no := `(?:(?:` + words + `)[ ._-]*(\d{1,3}|\b[ivx]+\b)(?:\s*(?:of|von|/)\s*\d{1,3})?|(\d{1,3})\. ?(?:` + words + `))`
	return mark{
		last:  regexp.MustCompile(`(?i)[\s\-–—:,_(\[]+` + no + `((?:,[^)\]]*)?[\s)\]]*(?:[(\[][^)\]]*[)\]]\s*)*)$`),
		first: regexp.MustCompile(`(?i)^[(\[]*` + no + `(?:$|[\s)\]\-–—:,_]+)`),
	}
}

// CutDisc takes the mark of a disc off a title, see mark.cut.
func CutDisc(title string) (name, no, rest string) { return discMark.cut(title) }

// CutPart takes the mark of a disc or a part off a title, see mark.cut.
func CutPart(title string) (name, no, rest string) { return partMark.cut(title) }

// Roman is the number of a mark in letters, 2 for "ii", or below 1 if it is none.
func Roman(no string) int { return slices.Index(romans, no) }

// Romans are those numbers, from 1 on.
func Romans() []string { return slices.Clone(romans[1:]) }

// romans are the numbers a mark may have in letters, "Part II".
var romans = []string{"", "i", "ii", "iii", "iv", "v", "vi", "vii", "viii", "ix", "x", "xi", "xii"}

// partWord is a word for a disc or a part anywhere in a title, with or without a number:
// "Fog (Disc One)".
var partWord = regexp.MustCompile(`(?i)(?:^|\P{L})(?:` + partWords + `)(?:\P{L}|$)`)

// cut takes the mark off a title. name is the title in the form to compare, no the
// number as written, or "". rest is what stood behind the mark: "whole", or the
// title of the book, "Saga CD 1 (Fog)". If nothing else names the book, "(CD 1)
// (Fog)", that is the name.
func (m mark) cut(title string) (name, no, rest string) {
	title = strings.Join(strings.Fields(title), " ")
	if found := m.last.FindStringSubmatch(title); found != nil {
		title, no, rest = strings.TrimSuffix(title, found[0]), found[1]+found[2], found[3]
	}
	if found := m.first.FindStringSubmatch(title); found != nil {
		title, no = strings.TrimPrefix(title, found[0]), cmp.Or(no, found[1]+found[2])
	}
	name, rest = model.AnyCaseForm(title), model.AnyCaseForm(strings.Trim(rest, " ,()[]"))
	if name == "" {
		return rest, no, ""
	}
	return name, no, rest
}

// Writers is a list of names in the form to compare.
func Writers(names []string) string {
	var out []string
	for _, name := range names {
		out = append(out, model.AnyCaseForm(name))
	}
	slices.Sort(out)
	return strings.Join(out, ";")
}

// SaidBy is what a file names.
func SaidBy(track model.Track) model.BookSaid {
	book := plan.ReadBook(track.Tags)
	return model.BookSaid{Title: book.Title, Authors: book.Authors, ASIN: book.Clean().ASIN}
}

// Mixed says whether files name more than one album, and more than one author.
// The disc, case and Unicode form aside: "Fog (CD 1)" and "fog - Disc 2" are one.
// A file that names none says nothing.
func Mixed(said []model.BookSaid) (titles, authors bool) {
	names, rests, people := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, one := range said {
		name, _, rest := discMark.cut(one.Title)
		names[name], rests[rest], people[Writers(one.Authors)] = true, true, true
	}
	for _, seen := range []map[string]bool{names, rests, people} {
		delete(seen, "")
	}
	return len(names) > 1 || len(rests) > 1, len(people) > 1
}

// Mix is what the files of a folder name, if that may be several books.
type Mix struct {
	Titles, Authors bool // what differs
	Beside          bool // some lie beside folders that are no discs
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
	out := Mix{Beside: beside(book.Files[:book.Audio])}
	var said []model.BookSaid
	at := map[string]int{}
	for _, file := range book.Files[:book.Audio] {
		if file.Said == nil {
			continue
		}
		said = append(said, *file.Said)
		name, _, rest := discMark.cut(file.Said.Title)
		key := strings.Join([]string{name, rest, Writers(file.Said.Authors)}, "\n")
		if out.Beside {
			key += "\n" + path.Dir(file.Name)
		}
		i, known := at[key]
		if !known {
			i, at[key] = len(out.Groups), len(out.Groups)
			out.Groups = append(out.Groups, MixGroup{BookSaid: *file.Said})
		}
		out.Groups[i].Files = append(out.Groups[i].Files, file.Name)
	}
	if out.Titles, out.Authors = Mixed(said); !out.Titles && !out.Authors && !out.Beside {
		return nil
	}
	return &out
}

// Apart says whether the audio files of a book lie in several folders not all of
// which look like its discs: they may be several books.
func Apart(parts []model.BookFile) bool {
	folders := foldersOf(parts)
	delete(folders, ".")
	named := false
	for folder := range folders {
		named = named || !IsDisc(path.Base(folder))
	}
	return named && len(foldersOf(parts)) > 1
}

// beside is Apart where one folder lies in another: loose files, and a book of its
// own below them.
//
//	1.mp3, Sea/1.mp3   but not 1.mp3, CD1/1.mp3
func beside(parts []model.BookFile) bool {
	folders := foldersOf(parts)
	for folder := range folders {
		if folder == "." || IsDisc(path.Base(folder)) {
			continue
		}
		for up := range Above(folder) {
			if folders[up] {
				return true
			}
		}
		if folders["."] {
			return true
		}
	}
	return false
}

func foldersOf(parts []model.BookFile) map[string]bool {
	out := map[string]bool{}
	for _, part := range parts {
		out[path.Dir(part.Name)] = true
	}
	return out
}

// mixShown is how many groups a page shows before the others fold.
const mixShown = 5

// First are the groups a page shows at once, Others those it folds.
func (m Mix) First() []MixGroup { return m.Groups[:min(len(m.Groups), mixShown)] }

// Others are the groups after the First.
func (m Mix) Others() []MixGroup { return m.Groups[len(m.First()):] }

// Seen names what a page showed of it, so a word of the owner holds for no other.
func (m Mix) Seen() string {
	data, _ := json.Marshal(m) // plain values
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:8])
}

// oneNamed says whether all audio files name the very same title and authors, and none
// the disc or part it is of: then that is the name of the whole book.
func oneNamed(book model.WaitingBook) bool {
	first := book.Files[0].Said
	return !partWord.MatchString(book.Wanted().Title) && !slices.ContainsFunc(book.Files[:book.Audio], func(f model.BookFile) bool {
		return f.Said.Title != first.Title || !slices.Equal(f.Said.Authors, first.Authors)
	})
}

// heard says whether it is known what the files name: not of a book listed
// before Kontor kept that. The next pass reads it again.
func heard(book model.WaitingBook) bool {
	return !slices.ContainsFunc(book.Files[:book.Audio], func(f model.BookFile) bool { return f.Said == nil })
}

// several says whether a change takes more than one file from the inbox. One
// alone cannot be of two books.
func several(planned model.Change) bool {
	taken := map[string]bool{}
	for _, step := range planned.Steps {
		if step.From.Root == model.RootInbox {
			taken[step.From.Rel] = true
		}
	}
	return len(taken) > 1
}

// mayStore refuses a change that takes files from the inbox, unless it is the
// newest preview of a waiting book, all of which is known, and which is one book
// or what the owner said yes to. Every import comes through here, by a page or by
// the command line. One that retires an original is asked for in GuardRetire; other
// changes pass.
func (s *Service) mayStore(planned model.Change) error {
	if planned.Retires() {
		if s.retiring == nil {
			return ErrNoBackup
		}
		return s.retiring(planned)
	}
	// A move to the other lane takes nothing in (lane.go).
	if planned.Kind == model.ChangeShelve || !several(planned) {
		return nil
	}
	waiting, err := s.in.Waiting.All()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(waiting, func(book model.WaitingBook) bool { return book.Plan == planned.ID })
	switch {
	case i < 0:
		return ErrNoPlan
	case waiting[i].Problem != "":
		return ErrProblem
	case !heard(waiting[i]):
		return ErrNotNow
	}
	if mix := mixOf(waiting[i]); mix != nil && mix.Seen() != s.in.said(planned.ID) {
		return fmt.Errorf("%w: take the book in on its page in the inbox", ErrMixed)
	}
	return nil
}

// agree notes what the owner said yes to, for as long as it is taken in.
func (in *inbox) agree(plan int64, shown string) {
	in.mu.Lock()
	defer in.mu.Unlock()
	in.agreed[plan] = shown
}

func (in *inbox) said(plan int64) string {
	in.mu.Lock()
	defer in.mu.Unlock()
	return in.agreed[plan]
}

func (in *inbox) done(plan int64) {
	in.mu.Lock()
	defer in.mu.Unlock()
	delete(in.agreed, plan)
}
