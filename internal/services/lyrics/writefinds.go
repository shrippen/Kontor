package lyrics

import (
	"errors"
	"maps"
	"slices"

	"kontor/internal/checks"
	"kontor/internal/match"
	"kontor/internal/plan"
)

// WriteSure writes the sure texts found for the tracks of an album, in the run
// over many albums. The owner said yes to them by the list of finds (L-07).
func (s *Service) WriteSure(folder string, run int64) error {
	if err := s.writable(); err != nil {
		return err
	}
	finds, err := s.parts.Store.Finds(folder)
	if err != nil {
		return err
	}
	chosen := map[string]string{}
	for name, find := range finds {
		if find.Sure && find.Lyric.Text != "" {
			chosen[name] = shownFind(find).Stamp
		}
	}
	if len(chosen) == 0 {
		return ErrStale
	}

	// A track that got its file since is left alone, the rest is written.
	err = s.writeFinds(folder, chosen, run)
	if errors.Is(err, ErrSkipped) {
		return nil
	}
	return err
}

// writeFinds writes what the owner ticked, if the track has no file of lyrics
// yet and the text is the one he saw.
func (s *Service) writeFinds(folder string, chosen map[string]string, run int64) error {
	finds, err := s.parts.Store.Finds(folder)
	if err != nil {
		return err
	}
	entry, err := s.now(folder)
	if err != nil {
		return err
	}

	var write []plan.TextFile
	var done []string
	taken := map[string]bool{}
	for _, name := range slices.Sorted(maps.Keys(chosen)) {
		find, ok := finds[name]
		_, track := trackOf(entry, name)
		_, side := checks.Sidecar(name, entry.Lyrics)
		if !ok || !track || side || shownFind(find).Stamp != chosen[name] {
			continue
		}
		done = append(done, name)
		// One album in two formats: one file for both.
		if file := beside(folder, name, match.LyricExt(find.Lyric.Text)); !taken[file] {
			taken[file] = true
			write = append(write, plan.TextFile{Path: file, Content: find.Lyric.Text})
		}
	}
	if len(write) == 0 {
		return ErrStale
	}
	if err := s.write(entry, write, nil, run); err != nil {
		return err
	}

	for _, name := range done {
		if err := s.parts.Store.Drop(folder, name); err != nil {
			return err
		}
	}
	if len(done) < len(chosen) {
		return ErrSkipped
	}
	return nil
}
