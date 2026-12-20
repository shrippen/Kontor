// Package settings reads kontor.yaml. Secrets never go there.
package settings

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"kontor/internal/model"
)

// FileName is the settings file in the config folder.
const FileName = "kontor.yaml"

// Settings is the content of kontor.yaml.
type Settings struct {
	Inbox   string `yaml:"inbox"`
	Library string `yaml:"library"`
	// Trash must be on the file system of the library, outside of it.
	Trash string `yaml:"trash"`
	// ReadOnly keeps every music file as it is. On until switched off.
	ReadOnly bool   `yaml:"read_only"`
	Listen   string `yaml:"listen"`
	// Proxies are the addresses of reverse proxies in front of Kontor;
	// from them X-Forwarded-For names the client (sign-in limits).
	Proxies []string `yaml:"proxies"`
	Paths   Paths    `yaml:"paths"`
	Tags    Tags     `yaml:"tags"`
}

// Paths are the rules for folder and file names (package paths).
type Paths struct {
	Rules   []PathRule    `yaml:"rules"`
	Replace []Replacement `yaml:"replace"`
	MaxName int           `yaml:"max_name"`
}

// PathRule is a path format for the albums that fit When.
type PathRule struct {
	When map[string]string `yaml:"when"`
	Path string            `yaml:"path"`
}

// Replacement changes what a regular expression finds in a name.
type Replacement struct {
	Find string `yaml:"find"`
	Put  string `yaml:"put"`
}

// Tags says how MusicBrainz' tags meet those a file has (package plan).
type Tags struct {
	Keep   []string `yaml:"keep"`
	Ignore []string `yaml:"ignore"`
	Remove []string `yaml:"remove"`
}

// Load reads the file in the config folder.
func Load(configDir string) (Settings, error) {
	set := Settings{ReadOnly: true, Listen: ":8080"}
	path := filepath.Join(configDir, FileName)

	file, err := os.Open(path)
	if err != nil {
		return set, err
	}
	defer file.Close()

	dec := yaml.NewDecoder(file)
	dec.KnownFields(true)
	if err := dec.Decode(&set); err != nil && !errors.Is(err, io.EOF) {
		return set, fmt.Errorf("%s: %w", path, err)
	}
	if err := set.check(); err != nil {
		return set, fmt.Errorf("%s: %w", path, err)
	}
	return set, nil
}

// Folders returns the three music folders.
func (s Settings) Folders() map[model.Root]string {
	return map[model.Root]string{
		model.RootInbox:   filepath.Clean(s.Inbox),
		model.RootLibrary: filepath.Clean(s.Library),
		model.RootTrash:   filepath.Clean(s.Trash),
	}
}

// check refuses folders that lie in one another: a trash inside the library
// would be scanned as music.
func (s Settings) check() error {
	folders := s.Folders()
	for root, path := range folders {
		if !filepath.IsAbs(path) {
			return fmt.Errorf("%s: need an absolute path, got %q", root, path)
		}
	}
	for a, outer := range folders {
		for b, inner := range folders {
			if a != b && strings.HasPrefix(inner+"/", outer+"/") {
				return fmt.Errorf("%s lies in %s", b, a)
			}
		}
	}
	return nil
}
