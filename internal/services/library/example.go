package library

import (
	"kontor/internal/model"
	"kontor/internal/paths"
	"kontor/internal/services/jobs"
)

// ErrCounting means the example is still worked out.
var ErrCounting = jobs.ErrCounting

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
// written. The queue and beat work out whatever else is kept that way, see jobs.Once.
type remembered struct {
	queue    *jobs.Queue // nil: nothing is kept, and every page works it out
	beat     func() (int64, error)
	examples jobs.Once[Shown]
	samples  jobs.Once[*sample] // of the builder, see builder.go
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
	return s.shown.examples.Get(s.shown.queue, s.shown.beat, askExample, text, func() (Shown, error) {
		trial, err := s.Try(text)
		return trial.Shown, err
	})
}

// examples picks of each kind the album taken in last; an invented one where
// there is none. One in a folder that is not all seen is none, as the
// maintenance leaves it alone.
func examples(rules *paths.Rules, sorted []first, thens []spot, among *paths.Catalogue, added map[string]int64, users users, hidden model.ShutSet) ([]Example, error) {
	latest, err := latestOfKind(sorted, added, func(i int) (bool, error) {
		return thens[i].dir != "" && !hidden.Touches(sorted[i].folder), nil
	})
	if err != nil {
		return nil, err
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
		out = append(out, exampleOf(rules, kind, sorted[i].folder, thens[i], users, hidden))
	}
	return out, nil
}

// exampleOf is the album in folder, "" for an invented one, as an example of
// its kind: where rules want it, and whether that folder is taken: another
// album is there, taken counts others that want it, or nobody can look into it.
func exampleOf(rules *paths.Rules, kind model.ExampleKind, folder string, to spot, taken users, hidden model.ShutSet) Example {
	out := Example{Kind: kind, Folder: folder, New: to.dir, File: to.file, Rule: to.rule}
	if to.rule > 0 {
		out.When = rules.Condition(to.rule)
	}
	moves := folder != "" && to.dir != "" && to.dir != folder
	out.Clash = moves && (taken.clash(folder, to.dir) || hidden.Touches(to.dir))
	return out
}

// latestOfKind is for each kind the index of the album taken in last, among
// those that will do.
func latestOfKind(sorted []first, added map[string]int64, does func(int) (bool, error)) (map[model.ExampleKind]int, error) {
	latest := map[model.ExampleKind]int{}
	for i, f := range sorted {
		kind := paths.KindOf(f.tags)
		if at, ok := latest[kind]; ok && added[f.folder] <= added[sorted[at].folder] {
			continue
		}
		ok, err := does(i)
		if err != nil {
			return nil, err
		}
		if ok {
			latest[kind] = i
		}
	}
	return latest, nil
}

// invented is the example of a kind the library has no album of.
func invented(rules *paths.Rules, kind model.ExampleKind, among *paths.Catalogue) (Example, error) {
	tags := paths.Invented(kind)
	to, err := place(rules, first{name: "1.flac", tags: tags}, among)
	out := exampleOf(rules, kind, "", to, nil, model.ShutSet{})
	out.Title, out.Artist = tags[model.TagAlbum][0], tags[model.TagAlbumArtist][0]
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
