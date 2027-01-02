package main

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"time"

	"kontor/internal/db"
	"kontor/internal/settings"
)

const mebibyte = 1 << 20

// copiesWait is how long the disk of the second copy may take to list them.
const copiesWait = 5 * time.Second

// copiesIn lists the copies of both folders, or those of the first if the disk
// of the second hangs; second may be "".
func copiesIn(first, second string, wait time.Duration) ([]db.Stored, error) {
	if second == "" {
		return db.Copies(first)
	}
	type listed struct {
		copies []db.Stored
		err    error
	}
	both := make(chan listed, 1)
	go func() {
		copies, err := db.Copies(first, second)
		both <- listed{copies, err}
	}()
	select {
	case got := <-both:
		return got.copies, got.err
	case <-time.After(wait):
		copies, err := db.Copies(first)
		return copies, errors.Join(err, fmt.Errorf("%s: the disk does not answer", second))
	}
}

// restore puts a copy in the place of kontor.db (A-04), or lists those there
// are. It opens no database but the copy, and takes the lock of rebuild.
func restore(out io.Writer, args []string, now time.Time) error {
	dir := configDir()
	set, err := settings.Load(dir)
	if err != nil {
		return err
	}
	copies, unread := copiesIn(filepath.Join(dir, backupDir), set.DatabaseCopy, copiesWait)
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
	kept, access, err := db.Restore(filepath.Join(dir, dbName), from, now)
	if kept != "" {
		fmt.Fprintln(out, "kontor.db as it was: "+oneLine(kept))
	}
	if err != nil {
		return err
	}
	fmt.Fprintln(out, "kontor.db is now: "+oneLine(from))
	fmt.Fprintln(out, "everyone is signed out")
	if access.Tokens > 0 {
		fmt.Fprintf(out, "tokens of the API that hold: %d, those of kontor.db as it was\n", access.Tokens)
	} else {
		fmt.Fprintln(out, "no token of the API holds; make new ones if you need any")
	}
	if access.Password == db.FromCopy {
		fmt.Fprintln(out, "the password is that of the copy; if you changed it since, set it anew: kontor password")
	}
	return nil
}
