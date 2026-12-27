package library

import (
	"cmp"
	"context"
	"strings"

	"kontor/internal/model"
	"kontor/internal/plan"
)

// The genre rules on the page of the tag rules, and applying those in use to
// the albums there are: a run over many albums (many.go).

// GenreEffect is a genre of the library and what the rules make of it: itself,
// others joined, or "" if it is left out.
type GenreEffect struct {
	Name      string
	Albums    int // that carry it, told by their first track
	Now, Then string
}

// HasGenreRules says whether the rules in use name genres.
func (s *Service) HasGenreRules() bool {
	return len(s.tags.Genres.Map)+len(s.tags.Genres.Drop) > 0
}

// TryGenres tells what the rules in use and those in text make of each genre,
// most albums first.
func (s *Service) TryGenres(text string) ([]GenreEffect, error) {
	tried, err := readTagRules(text)
	if err != nil {
		return nil, err
	}
	now, err := plan.NewTagRules(s.tags)
	if err != nil {
		return nil, err
	}
	then, err := plan.NewTagRules(tried)
	if err != nil {
		return nil, err
	}
	cards, err := s.albums.Cards()
	if err != nil {
		return nil, err
	}

	counts := map[string]int{}
	for _, c := range cards {
		countGenres(counts, c.Genre)
	}
	var out []GenreEffect
	for _, one := range ranked(oneSpelling(counts)) {
		becomes := func(rules plan.TagRules) string { return strings.Join(rules.Genres([]string{one.Name}), between) }
		out = append(out, GenreEffect{Name: one.Name, Albums: one.Count, Now: becomes(now), Then: becomes(then)})
	}
	return out, nil
}

// AskGenres queues the preview of the genre rules in use for every album they
// change. A protected genre and an ignored tag stay.
func (s *Service) AskGenres() error {
	rules, err := plan.NewTagRules(s.tags)
	if err != nil {
		return err
	}
	return s.ask(ForGenres, func(ctx context.Context) (Many, error) {
		var failed error
		out, err := s.plan(ctx, nil, func(entry model.Entry) map[string]model.Tags {
			wish := regenred(entry, rules)
			if len(wish) == 0 {
				return nil
			}
			kept, err := s.albums.Kept(entry.Album.Folder)
			failed = cmp.Or(failed, err)
			if err != nil || plan.KeepsGenre(kept) {
				return nil
			}
			return wish
		})
		return out, cmp.Or(err, failed)
	})
}

// unlessKept leaves out an album whose genre was protected since the preview.
func (s *Service) unlessKept(folder string, do func() error) func() error {
	return func() error {
		kept, err := s.albums.Kept(folder)
		if err != nil {
			return err
		}
		if plan.KeepsGenre(kept) {
			return ErrStale
		}
		return do()
	}
}

// regenred is what the genre rules change of an album, by file.
func regenred(entry model.Entry, rules plan.TagRules) map[string]model.Tags {
	out := map[string]model.Tags{}
	for _, track := range entry.Tracks {
		if track.Problem != "" {
			continue
		}
		if tags := rules.Regenre(track.Tags, track.Name); len(tags) > 0 {
			out[track.Name] = tags
		}
	}
	return out
}
