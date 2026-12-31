package library

import (
	"slices"
	"sync"

	"kontor/internal/checks"
	"kontor/internal/model"
)

// proposed keeps the proposals until something is written: the page of the
// maintenance and the number beside it in the menu ask for the same ones.
type proposed struct {
	beat func() (int64, error) // nil: nothing is kept
	// loudness says that it can be measured, so albums without are proposed.
	loudness bool

	mu    sync.Mutex
	known bool
	at    int64
	list  []model.Hint
}

// hintsEach is a guess at how many proposals an album has; more only cost time.
const hintsEach = 5

// ProposeLoudness has albums without loudness tags proposed: it can be
// measured. Call it before the pages are served.
func (s *Service) ProposeLoudness() { s.proposed.loudness = true }

// UseBeat has the proposals, the artists of the rules and the tags of the albums
// kept; beat is another number after each write to the database. Call it before the pages are served.
func (s *Service) UseBeat(beat func() (int64, error)) { s.proposed.beat = beat }

// Hints proposes the maintenance each album needs (L-09), from the
// catalogue, and the folders without music the last scan found. The list is
// shared: who reads it must not change it.
func (s *Service) Hints() ([]model.Hint, error) {
	s.Settle()
	if s.proposed.beat == nil {
		return s.hints()
	}
	s.proposed.mu.Lock()
	defer s.proposed.mu.Unlock()

	// Asked before the reading: what is written meanwhile makes it old.
	at, err := s.proposed.beat()
	if err != nil {
		return nil, err
	}
	if !s.proposed.known || s.proposed.at != at {
		list, err := s.hints()
		if err != nil {
			return nil, err
		}
		s.proposed.known, s.proposed.at, s.proposed.list = true, at, list
	}
	return s.proposed.list, nil
}

// hints works the proposals out, see Hints.
func (s *Service) hints() ([]model.Hint, error) {
	cards, err := s.albums.Cards()
	if err != nil {
		return nil, err
	}
	wanted, err := s.albums.Wanted()
	if err != nil {
		return nil, err
	}

	// A scan midway may have stored an album where an older proposal
	// wanted another: no move onto a folder in the catalogue.
	taken := make(map[string]bool, len(cards))
	var all []string
	for _, c := range cards {
		taken[model.FolderForm(c.Folder)] = true
		all = append(all, c.Folder)
	}
	shut, err := s.albums.Shut()
	if err != nil {
		return nil, err
	}
	hidden, others := shut.Set(), checks.DiscsOf(shut)
	// What is not seen now is no copy: the other one may be all there is.
	cards = slices.DeleteFunc(cards, func(c model.Card) bool { return hidden.Holds(c.Folder) })
	// A hint is large: grown step by step, the list is copied over and over.
	out := make([]model.Hint, 0, hintsEach*len(cards))
	for _, c := range cards {
		want := wanted[c.Folder]
		if taken[model.FolderForm(want.Path)] {
			want = model.Wanted{}
		}
		out = append(out, checks.Hints(known(c, want, hidden, others))...)
	}
	contents, err := s.albums.Contents()
	if err != nil {
		return nil, err
	}
	out = append(out, checks.Twins(cards, contents)...)
	out = append(out, checks.Clashes(cards, contents)...)

	rest, err := s.albums.Leftovers()
	if err != nil {
		return nil, err
	}
	out = append(out, checks.Bare(rest, all)...)

	strays, err := s.albums.Strays()
	if err != nil {
		return nil, err
	}
	out = append(out, checks.Lyrics(strays, cards)...)

	plains, err := s.albums.Plains()
	if err != nil {
		return nil, err
	}
	out = append(out, checks.PlainHints(plains, cards)...)

	if s.proposed.loudness {
		loudless, err := s.Loudless()
		if err != nil {
			return nil, err
		}
		out = append(out, checks.LoudHints(loudless, cards)...)
	}

	files, err := s.fileHints(cards)
	return append(out, files...), err
}

// fileHints are those about what the files themselves are: misnamed, damaged,
// made from a lossy one, sounding like another recording.
func (s *Service) fileHints(cards []model.Card) ([]model.Hint, error) {
	misnamed, err := s.albums.Misnamed()
	if err != nil {
		return nil, err
	}
	out := checks.EndingHints(misnamed, cards)

	damaged, err := s.albums.Damaged()
	if err != nil {
		return nil, err
	}
	out = append(out, checks.DamagedHints(damaged, cards)...)

	fakes, err := s.fakeHints(cards)
	if err != nil {
		return nil, err
	}
	out = append(out, fakes...)

	heard, err := s.soundHints(cards)
	return append(out, heard...), err
}

// Found is how many albums and folders have a hint, each once.
func (s *Service) Found() (model.Count, error) {
	hints, err := s.Hints()
	if err != nil {
		return model.Count{}, err
	}
	kinds := map[string][]model.HintKind{}
	for _, h := range hints {
		kinds[h.Card.Folder] = append(kinds[h.Card.Folder], h.Kind)
	}
	return model.CountHints(kinds), nil
}

// Loudless are the folders of the albums that lack values they can get.
func (s *Service) Loudless() ([]string, error) {
	folders, err := s.albums.Loudless()
	if err != nil {
		return nil, err
	}
	none, err := s.albums.NoLoudness()
	if err != nil || len(none) == 0 {
		return folders, err
	}
	all, err := s.albums.Folders()
	if err != nil {
		return nil, err
	}

	// Only the albums with such a file are judged again, from their tags.
	want := map[string]checks.Values{}
	for _, group := range checks.Together(all) {
		if !slices.ContainsFunc(group.Folders, func(f string) bool { return none[f] != nil }) {
			continue
		}
		values := checks.WithAlbum
		for _, folder := range group.Folders {
			for _, why := range none[folder] {
				if why == model.ValueUnread {
					values = checks.TrackOnly
				}
			}
		}
		for _, folder := range group.Folders {
			want[folder] = values
		}
	}

	out := make([]string, 0, len(folders))
	for _, folder := range folders {
		values, again := want[folder]
		if again {
			entry, err := s.albums.Entry(folder)
			if err != nil {
				return nil, err
			}
			if !checks.Lacks(entry.Tracks, none[folder], values) {
				continue
			}
		}
		out = append(out, folder)
	}
	return out, nil
}
