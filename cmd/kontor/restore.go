package main

import (
	"fmt"
	"io"
	"path/filepath"
	"time"

	"kontor/internal/db"
	"kontor/internal/settings"
)

const mebibyte = 1 << 20

// restore puts a copy in the place of kontor.db (A-04), or lists those there
// are. It opens no database but the copy.
func restore(out io.Writer, args []string, now time.Time) error {
	dir := configDir()
	set, err := settings.Load(dir)
	if err != nil {
		return err
	}
	dirs := []string{filepath.Join(dir, backupDir)}
	if set.DatabaseCopy != "" {
		dirs = append(dirs, set.DatabaseCopy)
	}
	copies, unread := db.Copies(dirs...)
	if unread != nil {
		fmt.Fprintln(out, "not every folder could be read: "+oneLine(unread.Error()))
	}

	switch len(args) {
	case 0:
		for _, one := range copies {
			fmt.Fprintf(out, "%s  %d MiB  %s\n", one.Made.Format(copyTime), one.Size/mebibyte, oneLine(one.Path))
		}
		return nil
	case 1:
	default:
		return errUsage
	}

	from := args[0]
	if filepath.Base(from) == from {
		for _, one := range copies {
			if filepath.Base(one.Path) == args[0] {
				from = one.Path
				break
			}
		}
	}
	release, err := lockConfig(dir)
	if err != nil {
		return err
	}
	defer release()
	kept, err := db.Restore(filepath.Join(dir, dbName), from, now)
	if kept != "" {
		fmt.Fprintln(out, "kontor.db as it was: "+oneLine(kept))
	}
	if err != nil {
		return err
	}
	fmt.Fprintln(out, "kontor.db is now: "+oneLine(from))
	return nil
}
