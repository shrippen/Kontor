package library

import (
	"cmp"
	"errors"
	"log/slog"
	"maps"
	"reflect"
	"slices"
	"time"

	"kontor/internal/checks"
	"kontor/internal/model"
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
	text, err := s.source.names.Text()
	if err != nil || s.config == "" {
		return RuleText{Text: text}, err
	}
	section, err := settings.ReadArtistSection(s.config)
	if err != nil {
		slog.Warn("the rules of the artist names cannot be saved", "err", err)
		return RuleText{Text: text, Unread: true}, nil
	}

	// Without the section the preset counts from the next start.
	next := section.Artists
	if section.Text == "" {
		next = settings.DefaultArtistLanguage()
	}
	return RuleText{Text: cmp.Or(section.Text, text), Stamp: section.Stamp, Waits: !reflect.DeepEqual(next, s.source.names)}, nil
}

// SaveArtistRules writes rules that work into kontor.yaml, for the next start.
// No file of music changes.
func (s *Service) SaveArtistRules(text, stamp string) error {
	if s.config == "" || stamp == "" {
		return ErrNoSave
	}
	if _, err := readArtistRules(text); err != nil {
		return err
	}
	err := settings.SaveArtistSection(s.config, text, stamp, time.Now())
	if errors.Is(err, settings.ErrSection) {
		return errors.Join(ErrRules, err)
	}
	return err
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

	found := map[string]ArtistEffect{} // by ID
	err = s.keptReleases(func(release model.Release) {
		now := checks.ArtistChoices(release, s.source.names)
		for id, then := range checks.ArtistChoices(release, tried) {
			was := now[id]
			if was.Named == then.Name && then.Named == then.Name {
				continue
			}
			found[id] = ArtistEffect{Name: then.Name, Country: cmp.Or(then.Country, found[id].Country), Now: was.Named, Then: then.Named}
		}
	})
	return slices.SortedFunc(maps.Values(found), func(a, b ArtistEffect) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.Country, b.Country))
	}), err
}
