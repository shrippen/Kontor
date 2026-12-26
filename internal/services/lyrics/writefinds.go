package lyrics

import (
	"errors"
	"maps"
	"slices"

	"kontor/internal/match"
	"kontor/internal/model"
	"kontor/internal/plan"
)

// WriteSure writes the sure texts found for the tracks of an album, in the run
// over many albums. The owner said yes to them by the list of finds (L-07);
// stamp is that of what the list counted.
func (s *Service) WriteSure(folder, stamp string, run int64) error {
	if err := s.writable(); err != nil {
		return err
	}
	chosen, err := s.sure(folder)
	if err != nil {
		return err
	}
	if len(chosen) == 0 || stampOf(chosen) != stamp {
		return ErrStale
	}

	// A track that got its file since is left alone, the rest is written.
	err = s.writeFinds(folder, chosen, run)
	if errors.Is(err, ErrSkipped) {
		return nil
	}
	return err
}

// sure are the sure texts of an album as the catalogue offers them: each
// track's name with the stamp of its text.
func (s *Service) sure(folder string) (map[string]string, error) {
	page, err := s.Album(folder)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, row := range page.Rows {
		if row.Found != nil && row.Found.Sure && row.Found.Lyric.Text != "" {
			out[row.Track.Name] = row.Found.Stamp
		}
	}
	return out, nil
}

// picked is what of the ticked texts can be written now.
type picked struct {
	entry model.Entry
	write []plan.TextFile
	done  []string // the tracks that get one of the files
}

// pick judges the ticked texts by the files as they are now: the track has no
// file of lyrics, is still the one searched for, and the text is the one the
// owner saw.
func (s *Service) pick(folder string, chosen map[string]string) (picked, error) {
	var out picked
	finds, err := s.parts.Store.Finds(folder)
	if err != nil {
		return out, err
	}
	marks, err := s.parts.Store.Marks(folder)
	if err != nil {
		return out, err
	}
	if out.entry, err = s.now(folder); err != nil {
		return out, err
	}

	taken := map[string]bool{}
	for _, name := range slices.Sorted(maps.Keys(chosen)) {
		find, ok := finds[name]
		track, there := trackOf(out.entry, name)
		if !ok || !there || shownFind(find).Stamp != chosen[name] ||
			!offered(queryOf(out.entry.Album, track), track, find, marks[name], out.entry.Lyrics) {
			continue
		}
		out.done = append(out.done, name)
		// One album in two formats: one file for both.
		if file := beside(folder, name, match.LyricExt(find.Lyric.Text)); !taken[file] {
			taken[file] = true
			out.write = append(out.write, plan.TextFile{Path: file, Content: find.Lyric.Text})
		}
	}
	return out, nil
}

// writeFinds writes what the owner ticked, as far as it still fits.
func (s *Service) writeFinds(folder string, chosen map[string]string, run int64) error {
	found, err := s.pick(folder, chosen)
	if err != nil {
		return err
	}
	if len(found.write) == 0 {
		return ErrStale
	}

	// Looked at once more under the lock: a change of tags may have run while
	// the write waited.
	still := func() error {
		again, err := s.pick(folder, chosen)
		if err == nil && !slices.Equal(again.write, found.write) {
			return ErrStale
		}
		return err
	}
	if err := s.write(found.entry, found.write, nil, run, still); err != nil {
		return err
	}

	for _, name := range found.done {
		if err := s.parts.Store.Drop(folder, name); err != nil {
			return err
		}
	}
	if len(found.done) < len(chosen) {
		return ErrSkipped
	}
	return nil
}
