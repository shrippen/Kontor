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
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"go.senan.xyz/taglib"

	"kontor/internal/files"
	"kontor/internal/model"
)

// Tags reads the tags of one audio file, every name as it is in the file.
func Tags(abs string) (model.Tags, error) {
	if err := files.Ordinary(abs); err != nil {
		return nil, fmt.Errorf("read tags of %s: %w", abs, err)
	}
	named, done, err := Named(abs)
	if err != nil {
		return nil, fmt.Errorf("read tags of %s: %w", abs, err)
	}
	defer done()
	tags, err := taglib.ReadTags(named)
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
	file, err := files.Open(abs)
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

// SameLibrary tells whether two libraries are one folder, e.g. through a link.
func SameLibrary(a, b files.Folders) (bool, error) {
	folderA, err := os.Stat(a[model.RootLibrary])
	if err != nil {
		return false, err
	}
	folderB, err := os.Stat(b[model.RootLibrary])
	if err != nil {
		return false, err
	}
	return os.SameFile(folderA, folderB), nil
}

// Exists tells whether there is a file or folder at the place.
func Exists(folders files.Folders, place model.Place) (bool, error) {
	abs, err := folders.Abs(place)
	if err != nil {
		return false, err
	}
	return files.Exists(abs)
}

// Taken tells whether something is at the place, other than a folder without
// any file in it, at whatever depth: such a one may be left where the disk did
// not let Kontor remove it.
func Taken(folders files.Folders, place model.Place) (bool, error) {
	abs, err := folders.Abs(place)
	if err != nil {
		return false, err
	}
	return taken(abs, filepath.WalkDir)
}

// walker is filepath.WalkDir; a test may have the disk change meanwhile.
type walker func(root string, fn fs.WalkDirFunc) error

func taken(dir string, walk walker) (bool, error) {
	taken := false
	err := walk(dir, func(at string, entry fs.DirEntry, err error) error {
		switch {
		case errors.Is(err, fs.ErrNotExist) && at == dir:
			return nil // the folder itself is not there
		case errors.Is(err, fs.ErrNotExist):
			// Gone since its name was read: somebody is at work here, and what
			// comes after it was not looked at.
		case err != nil || entry.IsDir():
			return err
		}
		taken = true
		return fs.SkipAll
	})
	return taken, err
}

// Folder reads an album folder with its subfolders (CD1, Scans). An audio
// file that cannot be read is an error: half an album must not pass as whole.
// With a pipe, socket or device in it nothing is read: an OddError names it.
func Folder(folders files.Folders, place model.Place) (model.Folder, error) {
	out, err := AsFound(folders, place)
	if err != nil {
		return out, err
	}
	for _, track := range out.Tracks {
		if track.Problem != "" {
			return out, fmt.Errorf("%s: %s", track.Place, track.Problem)
		}
	}
	return out, nil
}

// AsFound is Folder, but a file that cannot be read stays with its Problem.
func AsFound(folders files.Folders, place model.Place) (model.Folder, error) {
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
		if special(abs, entry) {
			return &OddError{File: filepath.ToSlash(rel)}
		}
		file, err := describe(place.Root, rel, abs, entry)
		names = append(names, file)
		return err
	})
	if err != nil {
		return out, err
	}

	return read(dir, place, names), nil
}

// OddError names a pipe, a socket or a device in a folder, or a link to one, by
// its "/" path in the folder.
type OddError struct{ File string }

func (e *OddError) Error() string { return fmt.Sprintf("%q: %v", e.File, files.ErrOdd) }

func (e *OddError) Unwrap() error { return files.ErrOdd }

// Odd names the first pipe or the like in a folder and below, as Folder finds
// it; "" for none. No file is read.
func Odd(folders files.Folders, place model.Place) (string, error) {
	dir, err := folders.Abs(place)
	if err != nil {
		return "", err
	}
	name := ""
	err = filepath.WalkDir(dir, func(abs string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || isTemp(entry) || !special(abs, entry) {
			return err
		}
		rel, err := filepath.Rel(dir, abs)
		if err != nil {
			return err
		}
		name = filepath.ToSlash(rel)
		return fs.SkipAll
	})
	return name, err
}

// special says whether an entry is a pipe or the like, or leads to one. A link
// that leads nowhere is none.
func special(abs string, entry fs.DirEntry) bool {
	if entry.Type()&fs.ModeSymlink == 0 {
		return files.Special(entry.Type())
	}
	info, err := os.Stat(abs)
	return err == nil && files.Special(info.Mode())
}

// Names lists every file below a folder, subfolders included, as "/" paths
// relative to it; none is opened. Half written files are left out.
func Names(folders files.Folders, place model.Place) ([]string, error) {
	dir, err := folders.Abs(place)
	if err != nil {
		return nil, err
	}

	var out []string
	err = filepath.WalkDir(dir, func(abs string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || isTemp(entry) {
			return err
		}
		rel, err := filepath.Rel(dir, abs)
		out = append(out, filepath.ToSlash(rel))
		return err
	})
	return out, err
}

// Damaged checks every audio file below a folder (E-13). The list is empty,
// not nil, when all are whole.
func Damaged(ctx context.Context, folders files.Folders, place model.Place) ([]model.Damaged, error) {
	dir, err := folders.Abs(place)
	if err != nil {
		return nil, err
	}
	names, err := Names(folders, place)
	if err != nil {
		return nil, err
	}

	out := []model.Damaged{}
	for _, name := range names {
		if !model.IsAudio(name) {
			continue
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		what, err := check(filepath.Join(dir, filepath.FromSlash(name)))
		if err != nil {
			return nil, err
		}
		if what != model.Whole {
			out = append(out, model.Damaged{File: name, What: what})
		}
	}
	return out, nil
}

// Here reads one folder without its subfolders, as the catalogue sees it.
// fs.ErrNotExist is said of the folder itself alone: a file that goes meanwhile
// is another error, as half an album must not pass as whole.
func Here(folders files.Folders, place model.Place) (model.Folder, error) {
	dir, err := folders.Abs(place)
	if err != nil {
		return model.Folder{}, err
	}
	return here(dir, place, os.ReadDir)
}

// lister is os.ReadDir; a test may have the disk change meanwhile.
type lister func(dir string) ([]fs.DirEntry, error)

func here(dir string, place model.Place, list lister) (model.Folder, error) {
	entries, err := list(dir)
	if err != nil {
		return model.Folder{}, err
	}

	var names []model.File
	for _, entry := range entries {
		if entry.IsDir() || isTemp(entry) {
			continue
		}
		file, err := describe(place.Root, entry.Name(), filepath.Join(dir, entry.Name()), entry)
		if errors.Is(err, fs.ErrNotExist) {
			return model.Folder{}, plain(entry.Name(), errGone)
		}
		if err != nil {
			return model.Folder{}, err
		}
		names = append(names, file)
	}

	out := read(dir, place, names)
	if err := stayed(dir, out.Tracks); err != nil {
		return model.Folder{}, err
	}
	return out, nil
}

// stayed makes sure no track that could not be read went meanwhile; one that is
// there and broken belongs to the album as it is.
func stayed(dir string, tracks []model.Track) error {
	for _, track := range tracks {
		if track.Problem == "" {
			continue
		}
		name := filepath.Base(track.Place.Rel)
		_, err := os.Lstat(filepath.Join(dir, name))
		if errors.Is(err, fs.ErrNotExist) {
			return plain(name, errGone)
		}
	}
	return nil
}

// Same tells whether a folder is as the catalogue knows it.
func Same(before, now []model.File) bool {
	if len(before) != len(now) {
		return false
	}
	byName := make(map[string]model.File, len(before))
	for _, file := range before {
		byName[file.Name] = file
	}
	for _, file := range now {
		known, ok := byName[file.Name]
		if !ok || known.Size != file.Size || !known.Changed.Equal(file.Changed) {
			return false
		}
	}
	return true
}

// SameButMarked is Same where a file stored with the time 0 counts by name and
// size: a migration set it so that the album is read again (0031, 0055).
func SameButMarked(before, now []model.File) bool {
	times := make(map[string]time.Time, len(now))
	for _, file := range now {
		times[file.Name] = file.Changed
	}

	filled := slices.Clone(before)
	for i := range filled {
		if filled[i].Changed.UnixNano() == 0 {
			filled[i].Changed = times[filled[i].Name]
		}
	}
	return Same(filled, now)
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
		if !model.IsAudio(file.Name) {
			out.Others = append(out.Others, file)
			if lyricExt(file.Name) {
				out.Lyrics = append(out.Lyrics, lyricsOf(dir, file.Name))
			}
			continue
		}

		track, err := readTrack(filepath.Join(dir, file.Name))
		if err != nil {
			track.Problem = err.Error()
		}
		// What cannot be opened says so in Problem already.
		track.Actual, _ = misnamed(filepath.Join(dir, file.Name))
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
	if err := files.Ordinary(abs); err != nil {
		return model.Track{}, fmt.Errorf("read tags: %w", err)
	}
	named, done, err := Named(abs)
	if err != nil {
		return model.Track{}, fmt.Errorf("read tags: %w", err)
	}
	defer done()
	tags, err := taglib.ReadTags(named)
	if err != nil {
		return model.Track{}, fmt.Errorf("read tags: %w", err)
	}
	props, err := taglib.ReadProperties(named)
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

// describe names a file by size and time. For a link to a file in the library
// those of the file behind it count, else a change there is not seen; a link
// that leads nowhere or to a folder counts as itself, as do the inbox's.
func describe(root model.Root, name, abs string, entry fs.DirEntry) (model.File, error) {
	info, err := entry.Info()
	if err != nil {
		return model.File{}, err
	}
	if root == model.RootLibrary && info.Mode()&fs.ModeSymlink != 0 {
		if target, err := os.Stat(abs); err == nil && target.Mode().IsRegular() {
			info = target
		}
	}
	return model.File{Name: name, Size: info.Size(), Changed: info.ModTime(), Touched: touched(info)}, nil
}

func isTemp(entry fs.DirEntry) bool { return strings.HasPrefix(entry.Name(), model.OwnPrefix) }

func hasAudio(list []model.File) bool {
	for _, file := range list {
		if model.IsAudio(file.Name) {
			return true
		}
	}
	return false
}

// MarkName is the file that marks the library as the one Kontor knows.
const MarkName = model.OwnPrefix + "library"

// InboxMarkName is the file that marks the inbox as the one Kontor knows.
const InboxMarkName = model.OwnPrefix + "inbox"

// Mark reads the library's mark; "" if it has none.
func Mark(folders files.Folders) (string, error) { return markAt(folders, model.RootLibrary, MarkName) }

// InboxMark reads the inbox's mark; "" if it has none or is not there.
func InboxMark(folders files.Folders) (string, error) {
	return markAt(folders, model.RootInbox, InboxMarkName)
}

func markAt(folders files.Folders, root model.Root, name string) (string, error) {
	mark, err := os.ReadFile(filepath.Join(folders[root], name))
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	return strings.TrimSpace(string(mark)), err
}

// touched is the inode's change time: it moves with every write, also one
// that sets the modification time back, as rsync -a and cp -p do.
func touched(info fs.FileInfo) time.Time {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return info.ModTime()
	}
	return time.Unix(stat.Ctim.Sec, stat.Ctim.Nsec)
}

// Music says whether a name is that of an audio file Kontor reads.
func Music(name string) bool { return model.IsAudio(name) }
