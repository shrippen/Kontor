package library

import (
	"encoding/json"
	"log/slog"
	"slices"
	"strings"

	"kontor/internal/checks"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
)

// Merging spellings of artists and genres (T-04). The groups are read from the
// catalogue; writing one is a run over many albums (many.go).

const askSpellings jobs.Kind = "library.spellings"

// ErrNoGroup means the spellings are not a group any more.
var ErrNoGroup = model.Unavailable("these spellings are no group any more; look again")

// Group is spellings of one name with the one to offer.
type Group struct {
	model.SpellingGroup
	Proposal string
}

// Groups are those of artists and of genres that the owner has not kept apart.
type Groups struct {
	Artists, Genres []Group
}

// Of picks the groups of one kind.
func (g Groups) Of(kind model.NameKind) []Group {
	if kind == model.NameGenre {
		return g.Genres
	}
	return g.Artists
}

// UseAnswers lets the proposals take English names from the kept answers of
// MusicBrainz; nothing is asked. Call it before use.
func (s *Service) UseAnswers(answers *repos.Answers) { s.answers = answers }

// Spellings returns the names written in several ways; ErrCounting while the
// albums are still read.
func (s *Service) Spellings() (Groups, error) {
	if s.many == nil {
		return s.readSpellings()
	}
	return s.many.spellings.get(s, askSpellings, "", s.readSpellings)
}

func (s *Service) readSpellings() (Groups, error) {
	seen := checks.NewSpellings()
	err := s.albums.Tagged(nil, func(folder string, track model.TrackRow) {
		if track.Problem == "" {
			seen.Add(folder, track.Tags)
		}
	})
	if err != nil {
		return Groups{}, err
	}
	chosen, err := s.keptChoices()
	if err != nil {
		return Groups{}, err
	}

	var out Groups
	if out.Artists, err = s.offered(seen.Groups(model.NameArtist), chosen); err != nil {
		return Groups{}, err
	}
	out.Genres, err = s.offered(seen.Groups(model.NameGenre), nil)
	return out, err
}

// offered drops the groups kept apart and adds the proposal of each.
func (s *Service) offered(found []model.SpellingGroup, chosen map[string]model.ArtistChoice) ([]Group, error) {
	if len(found) == 0 {
		return nil, nil
	}
	apart, err := s.albums.Apart(found[0].Kind)
	if err != nil {
		return nil, err
	}
	var out []Group
	for _, group := range found {
		if slices.ContainsFunc(apart, func(names []string) bool { return covers(names, group.Names()) }) {
			continue
		}
		out = append(out, Group{SpellingGroup: group, Proposal: checks.Proposed(group, chosen, s.source.names)})
	}
	return out, nil
}

func covers(all, some []string) bool {
	return !slices.ContainsFunc(some, func(name string) bool { return !slices.Contains(all, name) })
}

// keptChoices are what the rules say of the artists of the kept releases, by
// ID (checks.ArtistChoices); none if they never rename.
func (s *Service) keptChoices() (map[string]model.ArtistChoice, error) {
	out := map[string]model.ArtistChoice{}
	if !s.source.names.Renames() {
		return out, nil
	}
	err := s.keptReleases(func(release model.Release) {
		for id, one := range checks.ArtistChoices(release, s.source.names) {
			// An older answer may lack the country.
			if had, ok := out[id]; !ok || had.Country == "" || one.Country != "" {
				out[id] = one
			}
		}
	})
	return out, err
}

// keptReleases visits the releases of the kept answers of MusicBrainz.
func (s *Service) keptReleases(visit func(model.Release)) error {
	if s.answers == nil {
		return nil
	}
	return s.answers.Each(model.AnswersRelease, func(answer string) {
		var release model.Release
		if err := json.Unmarshal([]byte(answer), &release); err != nil {
			slog.Warn("read a kept answer", "err", err)
			return
		}
		visit(release)
	})
}

// group finds the group of exactly these names.
func (s *Service) group(kind model.NameKind, names []string) (Group, error) {
	found, err := s.Spellings()
	if err != nil {
		return Group{}, err
	}
	for _, group := range found.Of(kind) {
		if len(names) == len(group.Spellings) && covers(names, group.Names()) {
			return group, nil
		}
	}
	return Group{}, ErrNoGroup
}

// AskMerge queues the preview of writing to for all spellings of the group of
// these names.
func (s *Service) AskMerge(kind model.NameKind, names []string, to string) error {
	to = strings.TrimSpace(to)
	if to == "" {
		return ErrSame
	}
	group, err := s.group(kind, names)
	if err != nil {
		return err
	}

	rename := checks.Rename{Kind: kind, To: to}
	var folders []string
	for _, spelling := range group.Spellings {
		if spelling.Name == to {
			rename.Sort = spelling.Sort
		} else {
			rename.From = append(rename.From, spelling.Name)
		}
		folders = append(folders, spelling.Folders...)
	}
	slices.Sort(folders)

	return s.askPreview(ForNames, slices.Compact(folders), func(entry model.Entry) map[string]model.Tags {
		out := map[string]model.Tags{}
		for _, track := range entry.Tracks {
			if track.Problem == "" {
				out[track.Name] = checks.Respell(track.Tags, rename)
			}
		}
		return out
	})
}

// KeepApart notes that the spellings of this group are different names.
func (s *Service) KeepApart(kind model.NameKind, names []string) error {
	if _, err := s.group(kind, names); err != nil {
		return err
	}
	return s.albums.SetApart(kind, names)
}

// Apart lists the groups of spellings kept apart.
func (s *Service) Apart(kind model.NameKind) ([][]string, error) { return s.albums.Apart(kind) }

// Rejoin offers spellings kept apart for merging again.
func (s *Service) Rejoin(kind model.NameKind, names []string) error {
	return s.albums.Rejoin(kind, names)
}
