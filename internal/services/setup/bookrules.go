package setup

import (
	"errors"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"kontor/internal/settings"
)

// BookRules are the path rules of the library of audiobooks with this number,
// with the draft, and its name.
func (s *Service) BookRules(number int) (settings.Section, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.bookRules(number)
}

func (s *Service) bookRules(number int) (settings.Section, string, error) {
	data, set, err := s.draft(s.parts)
	if err != nil {
		return settings.Section{}, "", err
	}
	if number < 0 || number >= len(set.Libraries) {
		return settings.Section{}, "", ErrNoLibrary
	}
	rules, err := settings.BookRules(data, number)
	return rules, set.Libraries[number].Name, err
}

// StageBookRules takes the text of them into the draft. ErrOutdated if the
// number is another library's by now, or its rules are not those of stamp.
func (s *Service) StageBookRules(number int, name, text, stamp string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	have, called, err := s.bookRules(number)
	if err != nil {
		return err
	}
	if called != name || have.Stamp != stamp {
		return ErrOutdated
	}
	node, err := settings.RulesNode(strings.ReplaceAll(text, "\r\n", "\n"))
	if err != nil {
		return errors.Join(ErrRefused, err)
	}
	changed := s.parts[settings.LibrariesKey] != ""
	err = s.change(func(edit func([]string, *yaml.Node) error) error {
		return edit([]string{settings.LibrariesKey, strconv.Itoa(number), settings.PathsKey}, node)
	})
	if err != nil {
		return err
	}
	if !changed && s.parts[settings.LibrariesKey] == "" && strings.TrimSpace(text) != strings.TrimSpace(have.Text) {
		return errors.Join(ErrRefused, settings.ErrComments)
	}
	return nil
}
