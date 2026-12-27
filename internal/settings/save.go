package settings

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"
)

// The sections of kontor.yaml the pages write.
const (
	pathsKey   = "paths"
	tagsKey    = "tags"
	artistsKey = "artist_language"
	// backupTime names the version a save replaced:
	// kontor.yaml.2026-12-23T10-15-30.
	backupTime = "2006-01-02T15-04-05"
	partExt    = ".part"
)

var (
	// ErrOutdated means kontor.yaml has other rules by now than those the
	// owner started from.
	ErrOutdated = errors.New("the rules in kontor.yaml were changed meanwhile")
	// ErrSection means the text cannot take the place of "paths:" without
	// touching the rest of the file.
	ErrSection = errors.New("the rules do not fit into kontor.yaml")
)

// Section is one part of kontor.yaml, "paths:", "tags:" or "artist_language:",
// as it stands there.
type Section struct {
	Text  string
	Paths Paths // of "paths:"
	Tags  Tags  // of "tags:"
	// Artists is of "artist_language:".
	Artists ArtistLanguage
	Stamp   string // tells whether it is still the same
}

// ReadSection reads the path rules in the file of the config folder, which may
// be newer than those Kontor started with.
func ReadSection(configDir string) (Section, error) { return read(configDir, pathsKey) }

// ReadTagSection is ReadSection for the tag rules.
func ReadTagSection(configDir string) (Section, error) { return read(configDir, tagsKey) }

// ReadArtistSection is ReadSection for the names of artists.
func ReadArtistSection(configDir string) (Section, error) { return read(configDir, artistsKey) }

func read(configDir, key string) (Section, error) {
	data, err := os.ReadFile(filepath.Join(configDir, FileName))
	if err != nil {
		return Section{}, err
	}
	return sectionOf(data, key)
}

// only keeps the section of key, to compare it alone.
func only(set Settings, key string) Settings {
	switch key {
	case tagsKey:
		return Settings{Tags: set.Tags}
	case artistsKey:
		return Settings{ArtistLanguage: set.ArtistLanguage}
	}
	return Settings{Paths: set.Paths}
}

// parsed reads the text of the section of key into settings that hold it alone.
func parsed(text, key string) (out Settings, err error) {
	switch key {
	case tagsKey:
		out.Tags, err = ReadTags(text)
		return out, err
	case artistsKey:
		out.ArtistLanguage, err = ReadArtistLanguage(text)
		return out, err
	}
	out.Paths, err = ReadPaths(text)
	return out, err
}

// sectionOf finds the part in a settings file. ErrSection when the rules the
// file has are not those of the part found, as with "paths" in quotes.
func sectionOf(data []byte, key string) (Section, error) {
	set, err := whole(data)
	if err != nil {
		return Section{}, errors.Join(ErrSection, err)
	}
	_, text, _ := cut(string(data), key)
	if text != "" {
		found, err := parsed(text, key)
		if err != nil || !reflect.DeepEqual(found, only(set, key)) {
			return Section{}, errors.Join(ErrSection, err)
		}
	} else if !reflect.DeepEqual(only(set, key), Settings{}) {
		return Section{}, ErrSection
	}
	sum := sha256.Sum256([]byte(text))
	return Section{Text: text, Paths: set.Paths, Tags: set.Tags, Artists: set.ArtistLanguage, Stamp: hex.EncodeToString(sum[:])}, nil
}

// saving lets one save finish before the next reads the file.
var saving sync.Mutex

// SaveSection puts text in the place of "paths:" in kontor.yaml. The rest of
// the file stays to the byte, and the version before stays next to it. stamp
// is that of the section the owner started from. The new file is read before
// it takes the old one's place.
func SaveSection(configDir, text, stamp string, now time.Time) error {
	return save(configDir, pathsKey, text, stamp, now)
}

// SaveTagSection is SaveSection for "tags:".
func SaveTagSection(configDir, text, stamp string, now time.Time) error {
	return save(configDir, tagsKey, text, stamp, now)
}

// SaveArtistSection is SaveSection for "artist_language:".
func SaveArtistSection(configDir, text, stamp string, now time.Time) error {
	return save(configDir, artistsKey, text, stamp, now)
}

func save(configDir, key, text, stamp string, now time.Time) error {
	saving.Lock()
	defer saving.Unlock()
	path, err := filepath.EvalSymlinks(filepath.Join(configDir, FileName))
	if err != nil {
		return err
	}
	old, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	have, err := sectionOf(old, key)
	if err != nil {
		return err
	}
	if have.Stamp != stamp {
		return ErrOutdated
	}

	before, _, after := cut(string(old), key)
	fresh := []byte(before + asSection(text, key) + after)
	if err := fits(old, fresh, text, key); err != nil {
		return err
	}
	return replace(path, old, fresh, now)
}

// cut splits a settings file around a section, e.g. "paths:". Comments right above the next
// key belong to that key.
func cut(file, key string) (before, section, after string) {
	lines := strings.SplitAfter(file, "\n")
	start := len(lines)
	for i, line := range lines {
		if strings.HasPrefix(line, key+":") {
			start = i
			break
		}
	}
	end := start
	for i := start; i < len(lines); i++ {
		text := strings.TrimRight(lines[i], "\r\n")
		inside := i == start || strings.HasPrefix(text, " ")
		if !inside && text != "" && text[0] != '#' {
			break
		}
		if inside && strings.TrimSpace(text) != "" {
			end = i + 1
		}
	}
	return strings.Join(lines[:start], ""), strings.Join(lines[start:end], ""), strings.Join(lines[end:], "")
}

// asSection gives a text without the line of its key, e.g. "paths:", that line.
func asSection(text, key string) string {
	text = strings.TrimRight(strings.ReplaceAll(text, "\r\n", "\n"), "\n ") + "\n"
	if hasKey(text, key) {
		return text
	}
	return key + ":\n  " + strings.ReplaceAll(strings.TrimSuffix(text, "\n"), "\n", "\n  ") + "\n"
}

// fits says whether the new file differs from the old one in that section
// only, has those rules of text, and holds them where the page finds them again.
func fits(old, fresh []byte, text, key string) error {
	want, err := parsed(text, key)
	if err != nil {
		return errors.Join(ErrSection, err)
	}
	was, err := whole(old)
	if err != nil {
		return err
	}
	is, err := whole(fresh)
	if err != nil {
		return errors.Join(ErrSection, err)
	}
	switch key {
	case tagsKey:
		was.Tags = want.Tags
	case artistsKey:
		was.ArtistLanguage = want.ArtistLanguage
	default:
		was.Paths = want.Paths
	}
	if !reflect.DeepEqual(was, is) {
		return ErrSection
	}
	_, err = sectionOf(fresh, key)
	return err
}

// whole reads a settings file of one document.
func whole(data []byte) (Settings, error) {
	var set Settings
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&set); err != nil && !errors.Is(err, io.EOF) {
		return set, err
	}
	if err := dec.Decode(new(yaml.Node)); !errors.Is(err, io.EOF) {
		return set, errors.New("more than one document")
	}
	return set, nil
}

// replace writes the new file next to the old one, keeps that under another
// name and swaps them.
func replace(path string, old, fresh []byte, now time.Time) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if err := write(path+"."+now.Format(backupTime), old, info.Mode()); err != nil {
		return fmt.Errorf("keep the version before: %w", err)
	}
	part := path + partExt
	if err := os.Remove(part); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := write(part, fresh, info.Mode()); err != nil {
		return err
	}
	// Somebody may have saved the file while this ran.
	if now, err := os.ReadFile(path); err != nil || !bytes.Equal(now, old) {
		return errors.Join(ErrOutdated, err, os.Remove(part))
	}
	return os.Rename(part, path)
}

// write makes a file that is not there yet and waits until the disk has it.
func write(path string, data []byte, mode os.FileMode) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode.Perm())
	if err != nil {
		return err
	}
	_, err = file.Write(data)
	return errors.Join(err, file.Chmod(mode.Perm()), file.Sync(), file.Close())
}
