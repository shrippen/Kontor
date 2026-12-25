package scan

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"kontor/internal/files"
	"kontor/internal/model"
)

// Originals names what lies directly in a root: each folder with every file
// below it, hidden ones too, and each loose file. No file is opened.
//
//	Fog/CD1/1.mp3, Fog/cover.jpg, Sea.mp3 ─► Fog (2 files), Sea.mp3 (loose)
//
// Hidden entries of the root itself are left out (".Trash-1000", the marks of
// Kontor). What cannot be seen or moved is told as the Problem of its entry;
// any other error may be of the whole disk, so nothing is returned.
func Originals(ctx context.Context, folders files.Folders, root model.Root) ([]model.Original, error) {
	base, err := folders.Abs(model.Place{Root: root, Rel: "."})
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(base)
	if err != nil {
		return nil, err
	}

	var out []model.Original
	for _, entry := range entries {
		if notOriginal(entry) {
			continue
		}
		one, err := original(ctx, base, entry)
		if errors.Is(err, fs.ErrNotExist) {
			continue // gone since its name was read
		}
		if err != nil {
			return nil, err
		}
		out = append(out, one)
	}
	return out, nil
}

// notOriginal says whether an entry of the root is none: hidden ones, but for
// a title that begins with dots ("...und ewig"), and where a check of the disk
// puts what it finds.
func notOriginal(entry fs.DirEntry) bool {
	name := entry.Name()
	hidden := strings.HasPrefix(name, ".") && !strings.HasPrefix(name, "..")
	return hidden || entry.IsDir() && len(model.Shut{name}.Told()) == 0
}

// original walks one entry of the root.
func original(ctx context.Context, base string, entry fs.DirEntry) (model.Original, error) {
	out := model.Original{Name: entry.Name(), Loose: !entry.IsDir()}
	if out.Loose {
		if !entry.Type().IsRegular() {
			out.Problem = model.OriginalOdd
			return out, nil
		}
		file, err := describe(entry.Name(), entry)
		out.Files = []model.OriginalFile{{File: file}}
		return out, err
	}

	dir := filepath.Join(base, entry.Name())
	err := filepath.WalkDir(dir, func(abs string, entry fs.DirEntry, err error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if errors.Is(err, fs.ErrPermission) {
			out.Problem = model.OriginalShut
			return nil
		}
		if err != nil || entry.IsDir() {
			return err
		}
		if !entry.Type().IsRegular() {
			out.Problem = model.OriginalOdd
			return nil
		}
		if isTemp(entry) {
			out.Problem = model.OriginalOwn
		}

		rel, err := filepath.Rel(dir, abs)
		if err != nil {
			return err
		}
		file, err := describe(filepath.ToSlash(rel), entry)
		if errors.Is(err, fs.ErrPermission) {
			out.Problem = model.OriginalShut
			return nil
		}
		out.Files = append(out.Files, model.OriginalFile{File: file})
		return err
	})
	return out, err
}

// Estimated says whether the length the head of an audio file gives may be a
// guess: raw AAC has no place for it, and an MP3 only in a first frame that
// counts the others ("Xing", "Info", "VBRI"). Without that it is taken from
// size and bit rate, right only if that does not change.
func Estimated(folders files.Folders, place model.Place) (bool, error) {
	switch strings.ToLower(filepath.Ext(place.Rel)) {
	case ".aac":
		return true, nil
	case ".mp3":
	default:
		return false, nil
	}

	abs, err := folders.Abs(place)
	if err != nil {
		return false, err
	}
	file, err := files.Open(abs)
	if err != nil {
		return false, err
	}
	defer file.Close()

	start, err := afterID3(file)
	if err != nil {
		return false, err
	}
	data := make([]byte, 2*startSlack)
	n, err := file.ReadAt(data, start)
	if err != nil && !errors.Is(err, io.EOF) {
		return false, err
	}
	at := firstFrame(data[:n], 0, min(n, startSlack))
	return at < 0 || frameCount(data[at:n]) <= 1, nil
}
