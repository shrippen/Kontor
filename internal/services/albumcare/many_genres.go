package albumcare

import (
	"cmp"
	"context"

	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/services/library"
)

// The run that applies the genre rules in use (services/library) to the albums there
// are.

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
			return library.ErrKept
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
