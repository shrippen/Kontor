// Package scan reads the music folders. It never writes.
package scan

import (
	"context"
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

// isAudio tells by the extension whether a file carries tags.
func isAudio(name string) bool { return audioExts[strings.ToLower(filepath.Ext(name))] }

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
	return files.Exists(abs)
}

// Folder reads an album folder with its subfolders (CD1, Scans). An audio
// file that cannot be read is an error: half an album must not pass as whole.
func Folder(folders files.Folders, place model.Place) (model.Folder, error) {
	out := model.Folder{Place: place}
	dir, err := folders.Abs(place)
	if err != nil {
		return out, err
	}

	var names []model.File
	err = filepath.WalkDir(dir, func(abs string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || isTemp(entry) {
			return err
		}
		rel, err := filepath.Rel(dir, abs)
		if err != nil {
			return err
		}
		file, err := describe(rel, entry)
		names = append(names, file)
		return err
	})
	if err != nil {
		return out, err
	}

	out = read(dir, place, names)
	for _, track := range out.Tracks {
		if track.Problem != "" {
			return out, fmt.Errorf("%s: %s", track.Place, track.Problem)
		}
	}
	return out, nil
}

// Here reads one folder without its subfolders, as the catalogue sees it.
func Here(folders files.Folders, place model.Place) (model.Folder, error) {
	dir, err := folders.Abs(place)
	if err != nil {
		return model.Folder{}, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return model.Folder{}, err
	}

	var names []model.File
	for _, entry := range entries {
		if entry.IsDir() || isTemp(entry) {
			continue
		}
		file, err := describe(entry.Name(), entry)
		if err != nil {
			return model.Folder{}, err
		}
		names = append(names, file)
	}
	return read(dir, place, names), nil
}

// List names the files of every folder below a root that holds audio
// files, without opening them. Hidden folders are left out. rest counts
// the files of each folder without music in, below or above it: what is
// left of a moved album, e.g. "Ann/Old" with lyrics and a cover.
func List(ctx context.Context, folders files.Folders, root model.Root) (albums map[string][]model.File, rest map[string]int, err error) {
	base, err := folders.Abs(model.Place{Root: root, Rel: "."})
	if err != nil {
		return nil, nil, err
	}

	out := map[string][]model.File{}
	err = filepath.WalkDir(base, func(abs string, entry fs.DirEntry, err error) error {
		if err := errors.Join(err, ctx.Err()); err != nil {
			return err
		}
		if entry.IsDir() {
			if abs != base && strings.HasPrefix(entry.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if isTemp(entry) {
			return nil
		}

		folder, err := filepath.Rel(base, filepath.Dir(abs))
		if err != nil {
			return err
		}
		file, err := describe(entry.Name(), entry)
		out[folder] = append(out[folder], file)
		return err
	})
	if err != nil {
		return nil, nil, err
	}

	bare := map[string]int{}
	for folder, list := range out {
		if !hasAudio(list) {
			bare[folder] = len(list)
			delete(out, folder)
		}
	}
	return out, leftovers(out, bare), nil
}

// leftovers sums the files of bare folders that are neither in nor above
// an album under the topmost folder above no album: "Ann/Old/Scans"
// counts for "Ann/Old"; "Ann/Fog/Scans" and "Ann" (artist.jpg) belong to
// the album Ann/Fog.
func leftovers(albums map[string][]model.File, bare map[string]int) map[string]int {
	above := map[string]bool{}
	for folder := range albums {
		for d := filepath.Dir(folder); d != "."; d = filepath.Dir(d) {
			above[d] = true
		}
	}

	rest := map[string]int{}
	for folder, n := range bare {
		if folder == "." || above[folder] || inAlbum(albums, folder) {
			continue
		}
		top := folder
		for d := filepath.Dir(top); d != "." && !above[d]; d = filepath.Dir(d) {
			top = d
		}
		rest[top] += n
	}
	return rest
}

// inAlbum says whether a folder lies below an album's folder.
func inAlbum(albums map[string][]model.File, folder string) bool {
	for d := filepath.Dir(folder); d != "."; d = filepath.Dir(d) {
		if _, ok := albums[d]; ok {
			return true
		}
	}
	return false
}

// Read opens the audio files among the names List found. A file that cannot
// be read keeps its place and says so in Problem.
func Read(folders files.Folders, place model.Place, names []model.File) (model.Folder, error) {
	dir, err := folders.Abs(place)
	if err != nil {
		return model.Folder{}, err
	}
	return read(dir, place, names), nil
}

func read(dir string, place model.Place, names []model.File) model.Folder {
	out := model.Folder{Place: place}
	for _, file := range names {
		if !isAudio(file.Name) {
			out.Others = append(out.Others, file)
			continue
		}

		track, err := readTrack(filepath.Join(dir, file.Name))
		if err != nil {
			track.Problem = err.Error()
		}
		track.Place = model.Place{Root: place.Root, Rel: filepath.Join(place.Rel, file.Name)}
		track.Size, track.Changed = file.Size, file.Changed
		out.Tracks = append(out.Tracks, track)
	}
	return out
}

func readTrack(abs string) (model.Track, error) {
	// TagLib only says "invalid file" to a name in an old encoding.
	if !utf8.ValidString(abs) {
		return model.Track{}, fmt.Errorf("the name of %q is not UTF-8, rename it", abs)
	}
	tags, err := taglib.ReadTags(abs)
	if err != nil {
		return model.Track{}, fmt.Errorf("read tags: %w", err)
	}
	props, err := taglib.ReadProperties(abs)
	if err != nil {
		return model.Track{Tags: tags}, fmt.Errorf("read length: %w", err)
	}

	codec := props.Format
	if props.InnerCodec != "" {
		codec = props.InnerCodec
	}
	return model.Track{
		Length: props.Length,
		Audio: model.Audio{
			Codec:      strings.ToLower(codec),
			Bitrate:    int(props.BitRate),
			SampleRate: int(props.SampleRate),
			BitDepth:   int(props.BitDepth),
		},
		Pictures: len(props.Images),
		Tags:     tags,
	}, nil
}

func describe(name string, entry fs.DirEntry) (model.File, error) {
	info, err := entry.Info()
	if err != nil {
		return model.File{}, err
	}
	return model.File{Name: name, Size: info.Size(), Changed: info.ModTime()}, nil
}

func isTemp(entry fs.DirEntry) bool { return strings.HasPrefix(entry.Name(), TempPrefix) }

func hasAudio(list []model.File) bool {
	for _, file := range list {
		if isAudio(file.Name) {
			return true
		}
	}
	return false
}

// MarkName is the file that marks the library as the one Kontor knows.
const MarkName = ".kontor-library"

// Mark reads the library's mark; "" if it has none.
func Mark(folders files.Folders) (string, error) {
	mark, err := os.ReadFile(filepath.Join(folders[model.RootLibrary], MarkName))
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	return strings.TrimSpace(string(mark)), err
}
