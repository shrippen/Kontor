package library

import (
	"cmp"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"reflect"
	"slices"
	"sync"

	"kontor/internal/checks"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/settings"
)

// The page of the names of artists, like that of the tag rules: try, see which
// artists get another name, save into kontor.yaml.

// ArtistEffect is one artist some rules give another name, today's or those
// tried.
type ArtistEffect struct {
	Name      string // as MusicBrainz leads
	Country   string // "": none
	Now, Then string
}

// ArtistRulesText returns the rules of the names in kontor.yaml, or those in
// use when its part cannot be read.
func (s *Service) ArtistRulesText() (RuleText, error) {
	waits := func(section settings.Section) bool {
		// Without the section the preset counts from the next start.
		next := section.Artists
		if section.Text == "" {
			next = settings.DefaultArtistLanguage()
		}
		return !reflect.DeepEqual(next, s.source.names)
	}
	return s.ruleText(ruleSection{
		used:   s.source.names.Text,
		read:   settings.ReadArtistSection,
		waits:  waits,
		unread: "the rules of the artist names cannot be saved",
	})
}

// SaveArtistRules writes rules that work into kontor.yaml, for the next start.
// No file of music changes.
func (s *Service) SaveArtistRules(text, stamp string) error {
	check := func() error {
		_, err := readArtistRules(text)
		return err
	}
	return s.saveSection(settings.SaveArtistSection, check, text, stamp)
}

// readArtistRules reads the rules; ErrRules when they cannot be used.
func readArtistRules(text string) (settings.ArtistLanguage, error) {
	rules, err := settings.ReadArtistLanguage(text)
	if err != nil {
		return rules, errors.Join(ErrRules, err)
	}
	return rules, nil
}

// TryArtists tells which artists of the kept answers of MusicBrainz get another
// name today or with the rules in text, by name. MusicBrainz is not asked.
func (s *Service) TryArtists(text string) ([]ArtistEffect, error) {
	tried, err := readArtistRules(text)
	if err != nil {
		return nil, err
	}
	namings, err := s.artistNamings()
	if err != nil {
		return nil, err
	}

	found := map[string]ArtistEffect{} // by ID
	for _, one := range namings {
		was, then := checks.NamedBy(one, s.source.names), checks.NamedBy(one, tried)
		if was.Named == then.Name && then.Named == then.Name {
			continue
		}
		found[one.ID] = ArtistEffect{Name: then.Name, Country: cmp.Or(then.Country, found[one.ID].Country), Now: was.Named, Then: then.Named}
	}
	return slices.SortedFunc(maps.Values(found), func(a, b ArtistEffect) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.Country, b.Country))
	}), nil
}

// renamable keeps the artists of the kept answers while these stay as they are:
// decoding them takes seconds for a large library. After a write their stamp
// tells, which only reads them.
type renamable struct {
	mu    sync.Mutex
	known bool
	at    int64 // the beat the stamp was last asked at
	stamp repos.Stamp
	list  []model.ArtistNaming
}

// artistNamings are the artists some rules rename, by kept answer. The list is
// shared: who reads it must not change it.
func (s *Service) artistNamings() ([]model.ArtistNaming, error) {
	read := func() (list []model.ArtistNaming, err error) {
		err = s.KeptReleases(func(release model.Release) {
			list = append(list, checks.ArtistNamings(release)...)
		})
		return list, err
	}
	if s.proposed.beat == nil || s.answers == nil {
		return read()
	}
	s.renamable.mu.Lock()
	defer s.renamable.mu.Unlock()

	// Both asked before the reading: what is written meanwhile makes them old.
	at, err := s.proposed.beat()
	if err != nil {
		return nil, err
	}
	if s.renamable.known && s.renamable.at == at {
		return s.renamable.list, nil
	}
	stamp, err := s.answers.Stamp(model.AnswersRelease)
	if err != nil {
		return nil, err
	}
	if s.renamable.known && s.renamable.stamp == stamp {
		s.renamable.at = at
		return s.renamable.list, nil
	}
	list, err := read()
	if err != nil {
		return nil, err
	}
	s.renamable.known, s.renamable.at, s.renamable.stamp, s.renamable.list = true, at, stamp, list
	return list, nil
}

// UseAnswers lets the proposals take English names from the kept answers of
// MusicBrainz; nothing is asked. Call it before use.
func (s *Service) UseAnswers(answers *repos.Answers) { s.answers = answers }

// KeptReleases visits the releases of the kept answers of MusicBrainz.
func (s *Service) KeptReleases(visit func(model.Release)) error {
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
