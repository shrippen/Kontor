// Package settings reads kontor.yaml. Secrets never go there.
package settings

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"kontor/internal/model"
)

// FileName is the settings file in the config folder.
const FileName = "kontor.yaml"

const (
	defaultScanEvery = 6 * time.Hour
	// shortestScanEvery keeps scans from running back to back: one over
	// the network takes a minute even when nothing changed.
	shortestScanEvery = 10 * time.Minute

	// defaultSure is the match in percent from which an album in auto
	// imports itself (E-05); below lowestSure a guess would import.
	defaultSure = 95
	lowestSure  = 80

	// Other services are asked again after a week, "nothing there" after
	// a day: what is missing may be added soon.
	defaultAnswersFor = 7 * 24 * time.Hour
	defaultMissesFor  = 24 * time.Hour
)

// Settings is the content of kontor.yaml.
type Settings struct {
	Inbox   string `yaml:"inbox"`
	Library string `yaml:"library"`
	// Trash must be on the file system of the library, outside of it.
	Trash string `yaml:"trash"`
	// ReadOnly keeps every music file as it is. On until switched off.
	ReadOnly bool   `yaml:"read_only"`
	Listen   string `yaml:"listen"`
	// ScanEvery is how often the server reads what changed in the library.
	ScanEvery time.Duration `yaml:"scan_every"`
	// Sure is the match in percent from which an album in auto imports
	// itself.
	Sure int `yaml:"sure"`
	// Lyrics asks LRCLIB for the lyrics of each track on import.
	Lyrics bool `yaml:"lyrics"`
	// Tidy empties the comment of each imported track and removes its
	// embedded pictures when the album keeps its cover as a file, its own
	// or one taken out of the tracks (E-18).
	Tidy bool `yaml:"tidy"`
	// AnswersFor and MissesFor say how long an answer of MusicBrainz or
	// LRCLIB is kept, the second one "nothing there"; 0 keeps none.
	AnswersFor time.Duration `yaml:"answers_for"`
	MissesFor  time.Duration `yaml:"misses_for"`
	Paths      Paths         `yaml:"paths"`
	Tags       Tags          `yaml:"tags"`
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
	set := Settings{ReadOnly: true, Listen: ":8080", ScanEvery: defaultScanEvery, Sure: defaultSure, Lyrics: true, Tidy: true,
		AnswersFor: defaultAnswersFor, MissesFor: defaultMissesFor}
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

// check refuses folders that lie in one another, as a trash inside the
// library would be scanned as music, and scans back to back.
func (s Settings) check() error {
	if s.ScanEvery < shortestScanEvery {
		return fmt.Errorf("scan_every: at least %v, got %v", shortestScanEvery, s.ScanEvery)
	}
	if s.Sure < lowestSure || s.Sure > 100 {
		return fmt.Errorf("sure: from %d to 100, got %d", lowestSure, s.Sure)
	}
	if s.AnswersFor < 0 || s.MissesFor < 0 {
		return fmt.Errorf("answers_for, misses_for: not below 0, got %v and %v", s.AnswersFor, s.MissesFor)
	}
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
