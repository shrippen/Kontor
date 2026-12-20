// Package scan reads the music folders. It never writes.
package scan

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"go.senan.xyz/taglib"

	"kontor/internal/files"
	"kontor/internal/model"
)

// TempPrefix starts the name of a half written file (files/apply).
const TempPrefix = ".kontor-"

var audioExts = map[string]bool{
	".aac": true, ".aif": true, ".aiff": true, ".alac": true, ".ape": true, ".flac": true,
	".m4a": true, ".mp3": true, ".mpc": true, ".ogg": true, ".opus": true, ".wav": true,
	".wma": true, ".wv": true,
}

// IsAudio tells by the extension whether a file carries tags.
func IsAudio(name string) bool { return audioExts[strings.ToLower(filepath.Ext(name))] }

// Tags reads the tags of one audio file, every name as it is in the file.
func Tags(abs string) (model.Tags, error) {
	tags, err := taglib.ReadTags(abs)
	if err != nil {
		return nil, fmt.Errorf("read tags of %s: %w", abs, err)
	}
	return tags, nil
}

// SumAt returns the hash of the file at a place.
func SumAt(folders files.Folders, place model.Place) (string, error) {
	abs, err := folders.Abs(place)
	if err != nil {
		return "", err
	}
	return Sum(abs)
}

// Sum returns the hash of a whole file.
func Sum(abs string) (string, error) {
	file, err := os.Open(abs)
	if err != nil {
		return "", err
	}
	defer file.Close()

	sum := sha256.New()
	if _, err := io.Copy(sum, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(sum.Sum(nil)), nil
}

// Empty tells whether a root has no visible file or folder.
func Empty(folders files.Folders, root model.Root) (bool, error) {
	entries, err := os.ReadDir(folders[root])
	if err != nil {
		return false, err
	}
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), ".") {
			return false, nil
		}
	}
	return true, nil
}

// Exists tells whether there is a file or folder at the place.
func Exists(folders files.Folders, place model.Place) (bool, error) {
	abs, err := folders.Abs(place)
	if err != nil {
		return false, err
	}
	_, err = os.Lstat(abs)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// Folder reads an album folder with its subfolders (CD1, Scans). An audio
// file that cannot be read is an error: half an album must not pass as whole.
func Folder(folders files.Folders, place model.Place) (model.Folder, error) {
	out := model.Folder{Place: place}
	dir, err := folders.Abs(place)
	if err != nil {
		return out, err
	}

	err = filepath.WalkDir(dir, func(abs string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || strings.HasPrefix(entry.Name(), TempPrefix) {
			return nil
		}

		rel, err := filepath.Rel(dir, abs)
		if err != nil {
			return err
		}
		if !IsAudio(abs) {
			out.Others = append(out.Others, rel)
			return nil
		}

		track, err := readTrack(abs, entry)
		if err != nil {
			return err
		}
		track.Place = model.Place{Root: place.Root, Rel: filepath.Join(place.Rel, rel)}
		out.Tracks = append(out.Tracks, track)
		return nil
	})
	return out, err
}

func readTrack(abs string, entry fs.DirEntry) (model.Track, error) {
	// TagLib only says "invalid file" to a name in an old encoding.
	if !utf8.ValidString(abs) {
		return model.Track{}, fmt.Errorf("the name of %q is not UTF-8, rename it", abs)
	}
	info, err := entry.Info()
	if err != nil {
		return model.Track{}, err
	}
	tags, err := Tags(abs)
	if err != nil {
		return model.Track{}, err
	}
	props, err := taglib.ReadProperties(abs)
	if err != nil {
		return model.Track{}, fmt.Errorf("read length of %s: %w", abs, err)
	}
	return model.Track{Size: info.Size(), Length: props.Length, Tags: tags}, nil
}
