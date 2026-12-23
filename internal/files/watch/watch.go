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

	"github.com/fsnotify/fsnotify"
)

// Changes sends a signal on the returned channel whenever a file or
// folder below one of roots is created, written, moved or removed. A
// burst of changes may come as one signal. A root that does not exist is
// skipped with a warning and not watched later (nor one deleted and made
// again). inotify does not see what another machine writes into a
// network mount (SMB, NFS); the caller needs another way for that.
func Changes(ctx context.Context, roots []string) (<-chan struct{}, error) {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	for _, root := range roots {
		err := addTree(w, root)
		if errors.Is(err, fs.ErrNotExist) {
			slog.Warn("watch: folder missing, not watched", "path", root)
			continue
		}
		if err != nil {
			w.Close()
			return nil, err
		}
	}

	out := make(chan struct{}, 1)
	go follow(ctx, w, out)
	return out, nil
}

// follow passes events on until ctx ends. A new folder is watched too,
// with all it already holds: a copied tree may be complete before its
// watch is in place. So is one whose rights change: it, or what lies below, may
// have been shut before. To watch a folder twice changes nothing.
func follow(ctx context.Context, w *fsnotify.Watcher, out chan<- struct{}) {
	defer w.Close()
	for {
		select {
		case <-ctx.Done():
			return
		case ev := <-w.Events:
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
