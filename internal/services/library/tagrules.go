package library

import (
	"errors"
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync"

	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/settings"
)

// The page of the tag rules (S-05), like that of the path rules (S-01, S-02):
// try, see how many albums carry each tag, save into kontor.yaml.

// TagRule says what becomes of a tag a proposal brings.
type TagRule string

const (
	NoTagRule TagRule = "" // the proposal is written
	KeepTag   TagRule = "keep"
	IgnoreTag TagRule = "ignore"
	RemoveTag TagRule = "remove"
)

// TagEffect is one tag some rules name, today's or those tried.
type TagEffect struct {
	Name      string
	Now, Then TagRule
	Albums    int    // that carry it, told by their first track
	Example   string // a value of it, "" if no album has one
	In        string // the title of that album
}

// UseTags tells the service the tag rules in use. Call it before use.
func (s *Service) UseTags(used settings.Tags) { s.tags = used }

// TagRulesText returns the tag rules of kontor.yaml, or those in use when its
// part cannot be read.
func (s *Service) TagRulesText() (RuleText, error) {
	return s.ruleText(ruleSection{
		used:   s.tags.Text,
		read:   settings.ReadTagSection,
		waits:  func(section settings.Section) bool { return !sameTagRules(section.Tags, s.tags) },
		unread: "the tag rules cannot be saved",
	})
}

// sameTagRules says whether two settings name the same tags per rule and the
// same genre rules.
func sameTagRules(a, b settings.Tags) bool {
	return reflect.DeepEqual(rulesByTag(a), rulesByTag(b)) && reflect.DeepEqual(a.Genres, b.Genres)
}

// SaveTagRules writes rules that work into kontor.yaml, for the next start. No
// file changes.
func (s *Service) SaveTagRules(text, stamp string) error {
	check := func() error {
		_, err := readTagRules(text)
		return err
	}
	return s.saveSection(settings.SaveTagSection, check, text, stamp)
}

// readTagRules reads tag rules; ErrRules when they cannot be used.
func readTagRules(text string) (settings.Tags, error) {
	set, err := settings.ReadTags(text)
	if err != nil {
		return set, errors.Join(ErrRules, err)
	}
	if _, err := plan.NewTagRules(set); err != nil {
		return set, errors.Join(ErrRules, err)
	}
	return set, nil
}

// rulesByTag is each named tag with its rule, by the one name of the tag:
// "year" is "DATE".
func rulesByTag(set settings.Tags) map[string]TagRule {
	out := map[string]TagRule{}
	for rule, names := range map[TagRule][]string{KeepTag: set.Keep, IgnoreTag: set.Ignore, RemoveTag: set.Remove} {
		for _, name := range names {
			out[plan.TagKey(name)] = rule
		}
	}
	return out
}

// TryTags tells what the rules in text meet in the library.
func (s *Service) TryTags(text string) ([]TagEffect, error) {
	set, err := readTagRules(text)
	if err != nil {
		return nil, err
	}
	now, then := rulesByTag(s.tags), rulesByTag(set)
	names := maps.Clone(then)
	maps.Copy(names, now)

	var out []TagEffect
	for _, name := range slices.Sorted(maps.Keys(names)) {
		out = append(out, TagEffect{Name: name, Now: now[name], Then: then[name]})
	}
	return out, s.carried(out)
}

// inTags keeps the tags the library carries until something is written.
type inTags struct {
	mu    sync.Mutex
	known bool
	at    int64 // the beat they were read at
	list  []model.Carried
}

// carriedTags counts the tags of the library, kept until something is written:
// each try of the rules asks for the same. The list is shared: who reads it must
// not change it.
func (s *Service) carriedTags() ([]model.Carried, error) {
	if s.proposed.beat == nil {
		return s.albums.Carried(plan.TagKey)
	}
	s.inTags.mu.Lock()
	defer s.inTags.mu.Unlock()

	// Asked before the reading: what is written meanwhile makes it old.
	at, err := s.proposed.beat()
	if err != nil {
		return nil, err
	}
	if s.inTags.known && s.inTags.at == at {
		return s.inTags.list, nil
	}
	list, err := s.albums.Carried(plan.TagKey)
	if err != nil {
		return nil, err
	}
	s.inTags.known, s.inTags.at, s.inTags.list = true, at, list
	return list, nil
}

// carried counts the albums that have each tag, under any of its names, and
// takes an example.
func (s *Service) carried(effects []TagEffect) error {
	tags, err := s.carriedTags()
	if err != nil {
		return err
	}
	titles := map[string]string{}
	if err := s.albums.Names(func(folder, _, title string) { titles[folder] = title }); err != nil {
		return err
	}

	for _, tag := range tags {
		i := slices.IndexFunc(effects, func(e TagEffect) bool { return tag.Name == e.Name })
		if i < 0 {
			continue
		}
		effects[i].Albums += tag.Albums
		if effects[i].Example == "" {
			effects[i].Example, effects[i].In = strings.Join(tag.Example, Between), titles[tag.Folder]
		}
	}
	return nil
}
