package inbox

import (
	"errors"
	"fmt"
	"io"
	"path"
	"slices"
	"strings"
	"syscall"
	"unicode"
	"unicode/utf8"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/services/change"
)

var (
	// ErrNoName means single files came without a name for their folder.
	ErrNoName = errors.New("the folder needs a name")
	// ErrBadName means a name could not be a file's in the inbox.
	ErrBadName = errors.New("this name cannot be used in the inbox")
	// ErrNoMusic means no audio file came.
	ErrNoMusic = errors.New("there is no music among the files")
	// ErrNoRoom means the disk of the inbox is full.
	ErrNoRoom = errors.New("there is no room left in the inbox")
)

// Upload is one file from the browser. Path is its name, with the folder
// chosen there in front if one was: "Fog/CD1/01.flac".
type Upload struct {
	Path string
	Data io.Reader
}

// Take puts the files next gives, until io.EOF, into a new folder of a
// lane (E-15) and returns the folder. name is the folder's; empty, it is
// that of the folder chosen in the browser. Hidden files stay out (wanted).
func (s *Service) Take(lane, name string, next func() (Upload, error)) (string, error) {
	if !s.Writes() {
		return "", ErrReadOnly
	}
	if !slices.Contains(listed, lane) {
		return "", ErrNoLane
	}
	file, err := next()
	if errors.Is(err, io.EOF) {
		return "", ErrNoMusic
	}
	if err != nil {
		return "", err
	}

	chosen, _, _ := strings.Cut(file.Path, "/")
	if chosen == file.Path {
		chosen = ""
	}
	if name = strings.TrimSpace(name); name == "" {
		name = chosen
	}
	if name == "" {
		return "", ErrNoName
	}
	if strings.Contains(name, "/") || !usable(name) || hidden(name) || s.rules.forBooks(lane+"/"+name) {
		return "", fmt.Errorf("%w: %q", ErrBadName, name)
	}

	to := model.Place{Root: model.RootInbox, Rel: lane + "/" + name}
	err = s.changes.Receive(to, func(put change.Put) error { return putAll(put, chosen, file, next) })
	return to.Rel, ofDisk(err)
}

// ofDisk names what the file system refused an upload for, so that a page
// need not know its errors.
func ofDisk(err error) error {
	if errors.Is(err, syscall.ENAMETOOLONG) {
		return fmt.Errorf("%w: %w", ErrBadName, err)
	}
	if errors.Is(err, syscall.ENOSPC) {
		return fmt.Errorf("%w: %w", ErrNoRoom, err)
	}
	return err
}

// putAll puts the first file and those that follow, without the folder
// chosen in the browser in front.
func putAll(put change.Put, chosen string, file Upload, next func() (Upload, error)) error {
	music := false
	for {
		rel := file.Path
		if chosen != "" {
			rel = strings.TrimPrefix(rel, chosen+"/")
		}
		if !usable(rel) {
			return fmt.Errorf("%w: %q", ErrBadName, file.Path)
		}
		take, err := wanted(rel)
		if err != nil {
			return err
		}
		if take {
			if err := put(rel, file.Data); err != nil {
				return err
			}
			music = music || scan.Music(rel)
		}

		if file, err = next(); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return err
		}
	}
	if !music {
		return ErrNoMusic
	}
	return nil
}

// usable says whether a path from the browser can be one below a folder:
// not empty, clean, not leading out, without control characters.
func usable(rel string) bool {
	return rel != "" && rel != "." && utf8.ValidString(rel) && path.Clean(rel) == rel && !path.IsAbs(rel) &&
		rel != ".." && !strings.HasPrefix(rel, "../") && !strings.ContainsFunc(rel, unicode.IsControl)
}

// appleDouble starts the file macOS puts beside another, with that one's
// name behind it: "._01.flac" holds no sound.
const appleDouble = "._"

// hidden says whether a part of the path starts with a dot, e.g. ".DS_Store".
func hidden(rel string) bool {
	return strings.HasPrefix(rel, ".") || strings.Contains(rel, "/.")
}

// wanted says whether a file comes along. Hidden ones do not, but music is
// never left out unsaid: "...One.flac" comes, and where no scan would find
// it (a hidden folder, Kontor's own prefix) the upload is refused.
func wanted(rel string) (bool, error) {
	folder, file := path.Split(rel)
	if !hidden(rel) {
		return true, nil
	}
	if !scan.Music(rel) || strings.HasPrefix(file, appleDouble) {
		return false, nil
	}
	if hidden(folder) || strings.HasPrefix(file, model.OwnPrefix) {
		return false, fmt.Errorf("%w: %q", ErrBadName, rel)
	}
	return true, nil
}
