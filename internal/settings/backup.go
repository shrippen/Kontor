package settings

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"kontor/internal/model"
)

// backupKey is the setting of the originals, as a message names it.
const backupKey = string(model.RootBackup)

// checkBackup is CheckBackup at the start, which a disk that hangs does not hold up.
func (s Settings) checkBackup(configDir string) error {
	if s.Backup == "" {
		return nil
	}
	if !filepath.IsAbs(s.Backup) {
		return fault(faultAbsolute, fmt.Errorf("%s: need an absolute path, got %q", backupKey, s.Backup), backupKey)
	}
	err := s.CheckBackup(configDir)
	if errors.Is(err, errSlow) {
		slog.Warn("the disk of backup, or of a folder it must not lie in, does not answer; where it lies is checked before an original goes to the trash")
		return nil
	}
	return err
}

// CheckBackup refuses a folder of originals that lies in a folder Kontor works
// in, or holds one. Links are followed: what goes from there to the trash must
// not be music, a book or Kontor's own data, which all lies in configDir. A
// disk that does not answer is an error.
func (s Settings) CheckBackup(configDir string) error {
	return inTime(diskWait, func() error { return s.apart(configDir) })
}

// apart is CheckBackup however long the disks take.
func (s Settings) apart(configDir string) error {
	others := s.workFolders()
	others["the config folder"] = configDir
	// A folder such as work/ may be a link to another place.
	entries, err := os.ReadDir(configDir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.Type()&os.ModeSymlink != 0 {
			others["config: "+entry.Name()] = filepath.Join(configDir, entry.Name())
		}
	}

	backup, err := resolved(s.Backup)
	if err != nil {
		return err
	}
	for name, path := range others {
		other, err := resolved(path)
		if err != nil {
			return err
		}
		if encloses(other, backup) || sameAbove(other, backup) {
			return fault(faultInBackup, fmt.Errorf("%s lies in %s", backupKey, name), s.fieldsOf(backupKey, name)...)
		}
		if encloses(backup, other) || sameAbove(backup, other) {
			return fault(faultInBackup, fmt.Errorf("%s lies in %s", name, backupKey), s.fieldsOf(name, backupKey)...)
		}
	}
	return nil
}

// diskWait is how long the disks may take to answer a check of where folders lie.
const diskWait = 5 * time.Second

// errSlow means a disk did not answer in time. That is no reason not to start:
// the page on health tells of it.
var errSlow = fault(faultSlow, errors.New("a disk does not answer"))

// inTime gives a check of the disk so long, else it is errSlow.
func inTime(wait time.Duration, check func() error) error {
	done := make(chan error, 1)
	go func() { done <- check() }()
	select {
	case err := <-done:
		return err
	case <-time.After(wait):
		return errSlow
	}
}

// checkDatabaseCopy refuses a folder in one of music or books: there a scan and
// other programs would find the copies.
func (s Settings) checkDatabaseCopy(configDir string) error {
	if s.DatabaseCopy == "" {
		return nil
	}
	if !filepath.IsAbs(s.DatabaseCopy) {
		return fault(faultAbsolute, fmt.Errorf("database_copy: need an absolute path, got %q", s.DatabaseCopy), "database_copy")
	}
	if filepath.Clean(s.DatabaseCopy) == filepath.Join(configDir, "backups") {
		return fault(faultCopyFirst, errors.New("database_copy is the folder of the first copy"), "database_copy")
	}
	for name, path := range s.notForCopies() {
		if encloses(filepath.Clean(path), filepath.Clean(s.DatabaseCopy)) {
			return fault(faultCopyIn, fmt.Errorf("database_copy lies in %s", name), s.fieldsOf("database_copy", name)...)
		}
	}
	err := inTime(diskWait, s.CheckCopy)
	if errors.Is(err, errSlow) {
		slog.Warn("the disk of database_copy, or of a folder it must not lie in, does not answer; where it lies is checked before the next copy")
		return nil
	}
	return err
}

// notForCopies are the folders the second copy must not lie in, by what the
// messages call them.
func (s Settings) notForCopies() map[string]string {
	out := s.workFolders()
	if s.Backup != "" {
		out[backupKey] = s.Backup
	}
	return out
}

// workFolders are the folders of music and books, their trashes and the artist
// pictures, those that are set, by what the messages call them: what neither
// backup nor the second copy may lie in.
func (s Settings) workFolders() map[string]string {
	out := map[string]string{"inbox": s.Inbox, "library": s.Library, "trash": s.Trash, "artist_images": s.ArtistImages}
	for _, library := range s.Libraries {
		out["libraries: "+library.Name+": library"] = library.Library
		out["libraries: "+library.Name+": trash"] = library.Trash
	}
	maps.DeleteFunc(out, func(_, path string) bool { return path == "" })
	return out
}

// CheckCopy refuses a folder for the second copy that lies in one of music or
// books, links and mounts followed. It waits for the disks however long they
// take.
func (s Settings) CheckCopy() error {
	inner, err := resolved(s.DatabaseCopy)
	if err != nil {
		return err
	}
	for name, path := range s.notForCopies() {
		outer, err := resolved(path)
		if err != nil {
			return err
		}
		if encloses(outer, inner) || sameAbove(outer, inner) {
			return fault(faultCopyIn, fmt.Errorf("database_copy lies in %s", name), s.fieldsOf("database_copy", name)...)
		}
	}
	return nil
}

// LibrariesThere says whether every folder of music and books holds something:
// one that is not there, or an empty mount point, may be where the second copy
// lies once its disk is mounted. The other folders CheckCopy asks may be empty.
func (s Settings) LibrariesThere() bool {
	libraries := []string{s.Library}
	for _, library := range s.Libraries {
		libraries = append(libraries, library.Library)
	}
	for name, dir := range s.notForCopies() {
		_, err := os.Stat(dir)
		// Kontor makes the trash itself, when it needs one.
		if errors.Is(err, fs.ErrNotExist) && strings.HasSuffix(name, "trash") {
			_, err = os.Stat(filepath.Dir(dir))
		}
		if err != nil {
			return false
		}
	}
	return !slices.ContainsFunc(libraries, func(dir string) bool {
		entries, err := os.ReadDir(dir)
		return err != nil || len(entries) == 0
	})
}

// encloses says whether inner is outer or lies in it.
func encloses(outer, inner string) bool {
	rel, err := filepath.Rel(outer, inner)
	return err == nil && filepath.IsLocal(rel)
}

// statDir is os.Stat; a test plays a second mount point with it.
var statDir = os.Stat

// sameAbove says whether outer is inner or a folder above it on the disk,
// whatever their names: one mounted in two places has two.
func sameAbove(outer, inner string) bool {
	want, err := statDir(outer)
	if err != nil {
		return false
	}
	for {
		if info, err := statDir(inner); err == nil && os.SameFile(want, info) {
			return true
		}
		up := filepath.Dir(inner)
		if up == inner {
			return false
		}
		inner = up
	}
}

// resolved is the absolute path with its links followed, as far as it is there:
// a disk may not be mounted yet.
func resolved(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	rest := ""
	for {
		found, err := filepath.EvalSymlinks(abs)
		if err == nil {
			return filepath.Join(found, rest), nil
		}
		up := filepath.Dir(abs)
		if up == abs {
			return "", errors.Join(fmt.Errorf("%q", path), err)
		}
		rest, abs = filepath.Join(filepath.Base(abs), rest), up
	}
}
