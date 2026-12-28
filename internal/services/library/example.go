package library

import (
	"errors"
	"time"

	"kontor/internal/model"
	"kontor/internal/paths"
	"kontor/internal/services/jobs"
)

// exampleWait is how long a page waits for its example, which takes a look
// at every album.
const exampleWait = 150 * time.Millisecond

// ErrCounting means the example is still worked out.
var ErrCounting = errors.New("the example is still worked out")

// Example is an album of one kind under some path rules.
type Example struct {
	Kind                  model.ExampleKind
	Folder, Artist, Title string // Folder is "" for an invented album
	Color                 string // of its cover; "" without one
	New                   string // the folder the rules want; Folder when it stays; "" without a path
	File                  string // the name of its first file then
	Rule                  int    // the number of the rule that did it, from 1
	When                  string // its condition; "" without one
	Clash                 bool   // New is taken: the album would stay
}

// Idle is a rule that places no album.
type Idle struct {
	Rule int
	When string
	By   int // the earlier rule that always takes its place; 0: none of the albums fits
}

// Shown is how some path rules look on the library.
type Shown struct {
	Examples []Example // one of each model.ExampleKinds
	Idle     []Idle
	Counted  int // the albums Idle was told from
}

// askExample is the job that works the example out.
const askExample jobs.Kind = "example"

// remembered is the example last asked for; it holds until something is
// written. The queue and beat work out whatever else is kept that way, see once.
type remembered struct {
	queue    *jobs.Queue // nil: nothing is kept, and every page works it out
	beat     func() (int64, error)
	examples once[Shown]
}

// UseJobs lets queue work the example out, and keep it until something is
// written, see repos.Pulse. Call it before use; the queue must run beside
// the pages, also while read-only, as it changes nothing.
func (s *Service) UseJobs(queue *jobs.Queue, beat func() (int64, error)) {
	s.shown.queue, s.shown.beat = queue, beat
}

// Shown shows by examples what the rules in text do. It is that of Try,
// worked out once; ErrCounting while that takes longer than a page may.
func (s *Service) Shown(text string) (Shown, error) {
	if _, err := rulesOf(text); err != nil {
		return Shown{}, err
	}
	return s.shown.examples.get(s, askExample, text, func() (Shown, error) {
		trial, err := s.Try(text)
		return trial.Shown, err
	})
}

// examples picks of each kind the album taken in last; an invented one where
// there is none. One in a folder that is not all seen is none, as the
// maintenance leaves it alone.
func examples(rules *paths.Rules, sorted []first, thens []spot, among *paths.Catalogue, added map[string]int64, users users, hidden model.ShutSet) ([]Example, error) {
	latest := map[model.ExampleKind]int{} // kind → index in sorted
	for i, f := range sorted {
		if thens[i].dir == "" || hidden.Touches(f.folder) {
			continue
		}
		kind := paths.KindOf(f.tags)
		if at, ok := latest[kind]; !ok || added[f.folder] > added[sorted[at].folder] {
			latest[kind] = i
		}
	}

	out := make([]Example, 0, len(model.ExampleKinds))
	for _, kind := range model.ExampleKinds {
		i, ok := latest[kind]
		if !ok {
			made, err := invented(rules, kind, among)
			if err != nil {
				return nil, err
			}
			out = append(out, made)
			continue
		}

		folder, to := sorted[i].folder, thens[i]
		clash := to.dir != folder && (users.clash(folder, to.dir) || hidden.Touches(to.dir))
		out = append(out, Example{Kind: kind, Folder: folder, New: to.dir, File: to.file, Rule: to.rule, When: rules.Condition(to.rule), Clash: clash})
	}
	return out, nil
}

// invented is the example of a kind the library has no album of.
func invented(rules *paths.Rules, kind model.ExampleKind, among *paths.Catalogue) (Example, error) {
	tags := paths.Invented(kind)
	to, err := place(rules, first{name: "1.flac", tags: tags}, among)
	out := Example{Kind: kind, Title: tags[model.TagAlbum][0], Artist: tags[model.TagAlbumArtist][0], New: to.dir, File: to.file, Rule: to.rule}
	if to.rule > 0 {
		out.When = rules.Condition(to.rule)
	}
	return out, err
}

// idle lists the rules that place none of the albums, told by thens.
func idle(rules *paths.Rules, thens []spot) []Idle {
	used := map[int]bool{}
	for _, to := range thens {
		used[to.rule] = true
	}

	var out []Idle
	for n := 1; n <= rules.Count(); n++ {
		by := rules.ShadowedBy(n)
		if by == 0 && (used[n] || len(thens) == 0) {
			continue
		}
		out = append(out, Idle{Rule: n, When: rules.Condition(n), By: by})
	}
	return out
}
