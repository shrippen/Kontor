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
	return originals(ctx, folders, root, filepath.WalkDir)
}

func originals(ctx context.Context, folders files.Folders, root model.Root, walk walker) ([]model.Original, error) {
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
		one, err := original(ctx, base, entry, walk)
		if errors.Is(err, fs.ErrNotExist) {
			if _, lost := os.Lstat(filepath.Join(base, entry.Name())); errors.Is(lost, fs.ErrNotExist) {
				continue // gone since its name was read
			}
			one.Problem, err = model.OriginalUnread, nil // a file in it went
		}
		if err != nil {
			return nil, err
		}
		out = append(out, one)
	}
	return out, nil
}

// Original is one entry of Originals as it is now; fs.ErrNotExist if it is gone.
func Original(ctx context.Context, folders files.Folders, root model.Root, name string) (model.Original, error) {
	base, err := folders.Abs(model.Place{Root: root, Rel: "."})
	if err != nil {
		return model.Original{}, err
	}
	info, err := os.Lstat(filepath.Join(base, name))
	if err != nil {
		return model.Original{}, err
	}
	return original(ctx, base, fs.FileInfoToDirEntry(info), filepath.WalkDir)
}

// Stat describes one file as it is now; a link counts as itself.
func Stat(folders files.Folders, place model.Place) (model.File, error) {
	abs, err := folders.Abs(place)
	if err != nil {
		return model.File{}, err
	}
	info, err := os.Lstat(abs)
	if err != nil {
		return model.File{}, err
	}
	return describe(place.Root, info.Name(), abs, fs.FileInfoToDirEntry(info))
}

// readPiece is how much ReadThrough reads before it asks again whether to go on.
const readPiece = 1 << 20

// ReadThrough reads all bytes of a file and keeps none: an error is that of the
// disk or the rights, whatever the file holds, or that of ctx.
func ReadThrough(ctx context.Context, folders files.Folders, place model.Place) error {
	abs, err := folders.Abs(place)
	if err != nil {
		return err
	}
	file, err := files.Open(abs)
	if err != nil {
		return err
	}
	defer file.Close()

	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		_, err := io.CopyN(io.Discard, file, readPiece)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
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
func original(ctx context.Context, base string, entry fs.DirEntry, walk walker) (model.Original, error) {
	out := model.Original{Name: entry.Name(), Loose: !entry.IsDir()}
	if out.Loose {
		if !entry.Type().IsRegular() {
			out.Problem = model.OriginalOdd
			return out, nil
		}
		file, err := describe(model.RootBackup, entry.Name(), filepath.Join(base, entry.Name()), entry)
		out.Files = []model.OriginalFile{{File: file}}
		return out, err
	}

	dir := filepath.Join(base, entry.Name())
	err := walk(dir, func(abs string, entry fs.DirEntry, err error) error {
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
		file, err := describe(model.RootBackup, filepath.ToSlash(rel), abs, entry)
		if errors.Is(err, fs.ErrPermission) {
			out.Problem = model.OriginalShut
			return nil
		}
		if err != nil {
			return err
		}
		out.Files = append(out.Files, model.OriginalFile{File: file})
		return nil
	})
	return out, err
}
