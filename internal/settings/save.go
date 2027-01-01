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
	"time"

	"gopkg.in/yaml.v3"
)

// The sections of kontor.yaml with a page of their own, as text.
const (
	PathsKey   = "paths"
	TagsKey    = "tags"
	ArtistsKey = "artist_language"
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
	// ErrComments means a text says the same with other comments: no change, and
	// nobody would know they were not saved.
	ErrComments = fmt.Errorf("%w: only comments differ", ErrSection)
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

// SectionOf reads one part in the text of kontor.yaml, which may be newer than
// the one Kontor started with.
func SectionOf(data []byte, key string) (Section, error) { return sectionOf(data, key) }

// put gives dst the section of key that src has.
func put(dst *Settings, src Settings, key string) {
	switch key {
	case TagsKey:
		dst.Tags = src.Tags
	case ArtistsKey:
		dst.ArtistLanguage = src.ArtistLanguage
	default:
		dst.Paths = src.Paths
	}
}

// only keeps the section of key, to compare it alone.
func only(set Settings, key string) (out Settings) {
	put(&out, set, key)
	return out
}

// parsed reads the text of the section of key into settings that hold it alone.
func parsed(text, key string) (out Settings, err error) {
	switch key {
	case TagsKey:
		out.Tags, err = ReadTags(text)
		return out, err
	case ArtistsKey:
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
		inside := i == start || strings.HasPrefix(text, " ") || flush(text)
		if !inside && text != "" && text[0] != '#' {
			break
		}
		if inside && strings.TrimSpace(text) != "" {
			end = i + 1
		}
	}
	return strings.Join(lines[:start], ""), strings.Join(lines[start:end], ""), strings.Join(lines[end:], "")
}

// flush says whether a line belongs to the list above though it is not moved in:
// an entry, or the end of one in brackets.
func flush(line string) bool {
	return line == "-" || strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "]") || strings.HasPrefix(line, "}")
}

// asSection gives a text without the line of its key, e.g. "paths:", that line.
func asSection(text, key string) string {
	text = strings.TrimRight(strings.ReplaceAll(text, "\r\n", "\n"), "\n ") + "\n"
	if hasKey(text, key) {
		return text
	}
	return key + ":\n  " + strings.ReplaceAll(strings.TrimSuffix(text, "\n"), "\n", "\n  ") + "\n"
}

// whole reads a settings file of one document.
func whole(data []byte) (Settings, error) {
	var set Settings
	if err := checkSpread(data); err != nil {
		return set, err
	}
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
// name and swaps them. ready is told that name right before the swap; if it
// fails, nothing changes.
func replace(path string, old, fresh []byte, now time.Time, ready func(before string) error) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	before := path + "." + now.Format(backupTime)
	if err := write(before, old, info.Mode()); err != nil {
		return fmt.Errorf("keep the version before: %w", err)
	}
	return swapIn(path, fresh, info.Mode(), func() error {
		// Somebody may have saved the file while this ran.
		if now, err := os.ReadFile(path); err != nil || !bytes.Equal(now, old) {
			return errors.Join(ErrOutdated, err)
		}
		return ready(before)
	})
}

// swapIn puts a new file in the place of path once the disk has all of it. If
// that or last fails, the file there stays.
func swapIn(path string, data []byte, mode os.FileMode, last func() error) error {
	part := path + partExt
	if err := os.Remove(part); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	err := write(part, data, mode)
	if err == nil && last != nil {
		err = last()
	}
	if err == nil {
		err = os.Rename(part, path)
	}
	if err != nil {
		_ = os.Remove(part) // what counts is err
	}
	return err
}

// Replace puts fresh in the place of kontor.yaml, which must still be old, on
// trial: the way back is noted before the swap, so that none is without it.
func Replace(configDir string, old, fresh []byte, now time.Time) error {
	path, err := filepath.EvalSymlinks(filepath.Join(configDir, FileName))
	if err != nil {
		return err
	}
	if have, err := os.ReadFile(path); err != nil || !bytes.Equal(have, old) {
		return errors.Join(ErrOutdated, err)
	}
	return replace(path, old, fresh, now, func(before string) error { return TryOut(configDir, before) })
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
