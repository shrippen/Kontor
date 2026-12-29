// Package watch tells when something is written below a folder, through
// inotify. It says only that, not what: the caller looks for itself.
package watch

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/fsnotify/fsnotify"
)

// Changes sends a signal on the returned channel whenever a file or
// folder below one of roots is created, written, moved or removed. A
// burst of changes may come as one signal. A root that does not exist is
// watched once it is made, if the folder above it is there; one deleted and
// made again is not. inotify does not see what another machine writes into a
// network mount (SMB, NFS); the caller needs another way for that.
func Changes(ctx context.Context, roots []string) (<-chan struct{}, error) {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	for _, root := range roots {
		err := addTree(w, root)
		if errors.Is(err, fs.ErrNotExist) {
			slog.Warn("watch: folder missing", "path", root)
			addAbove(w, root)
			continue
		}
		if err != nil {
			w.Close()
			return nil, err
		}
	}

	out := make(chan struct{}, 1)
	go follow(ctx, w, roots, out)
	return out, nil
}

// addAbove watches the folder that holds a missing root, to see that being made.
// Where that cannot be, the beat of Follow still finds the root.
func addAbove(w *fsnotify.Watcher, root string) {
	err := w.Add(filepath.Dir(root))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		slog.Warn("watch: missing folder not waited for", "path", root, "err", err)
	}
}

// below says whether a path is one of the roots or lies in one.
func below(path string, roots []string) bool {
	return slices.ContainsFunc(roots, func(root string) bool {
		root = filepath.Clean(root)
		return path == root || strings.HasPrefix(path, root+string(filepath.Separator))
	})
}

// follow passes events on until ctx ends. A new folder is watched too,
// with all it already holds: a copied tree may be complete before its
// watch is in place. So is one whose rights change: it, or what lies below, may
// have been shut before. To watch a folder twice changes nothing.
func follow(ctx context.Context, w *fsnotify.Watcher, roots []string, out chan<- struct{}) {
	defer w.Close()
	for {
		select {
		case <-ctx.Done():
			return
		case ev := <-w.Events:
			if !below(ev.Name, roots) {
				continue // beside a root that is waited for
			}
			if ev.Has(fsnotify.Create) || ev.Has(fsnotify.Chmod) {
				if err := addTree(w, ev.Name); err != nil && !errors.Is(err, fs.ErrNotExist) {
					slog.Warn("watch: folder not watched", "path", ev.Name, "err", err)
				}
			}
			signal(out)
		case err := <-w.Errors:
			// An overflow lost events: say "changed" so the caller looks.
			slog.Warn("watch inbox", "err", err)
			signal(out)
		}
	}
}

func signal(out chan<- struct{}) {
	select {
	case out <- struct{}{}:
	default: // one is already waiting
	}
}

// addTree watches path and every folder below it; a file is skipped, and so is
// a folder below that nobody may read or that is gone by now.
func addTree(w *fsnotify.Watcher, path string) error {
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return err
	}
	return filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			err = w.Add(p)
		}
		if p != path && (errors.Is(err, fs.ErrPermission) || errors.Is(err, fs.ErrNotExist)) {
			slog.Warn("watch: folder left out", "path", p, "err", err)
			return fs.SkipDir
		}
		return err
	})
}
