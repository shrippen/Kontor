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
	"kontor/internal/files/unzip"
	"kontor/internal/model"
	"kontor/internal/services/change"
)

var (
	// ErrNoName means single files came without a name for their folder.
	ErrNoName = errors.New("the folder needs a name")
	// ErrBadName means a name could not be a file's in the inbox.
	ErrBadName = errors.New("this name cannot be used in the inbox")
	// ErrNoMusic means no audio file came.
	ErrNoMusic = errors.New("there is no audio among the files")
	// ErrOneZIP means something else came beside a ZIP.
	ErrOneZIP = errors.New("a ZIP has to come alone")
	// What a ZIP is refused for.
	ErrBadZIP    = unzip.ErrDamaged
	ErrLockedZIP = unzip.ErrLocked
	ErrBigZIP    = unzip.ErrTooBig
	// ErrNoRoom means the disk of the inbox is full.
	ErrNoRoom = errors.New("there is no room left in the inbox")
)

// zipExt ends the name of an album packed in one file.
const zipExt = ".zip"

// Upload is one file from the browser. Path is its name, with the folder
// chosen there in front if one was: "Fog/CD1/01.flac".
type Upload struct {
	Path string
	Data io.Reader
}

// Take puts the files next gives, until io.EOF, into a new folder of a
// lane (E-15) and returns the folder. A lane is one of the music, or the
// folder of a library of audiobooks, e.g. "preview/Audiobooks". name is the
// folder's; empty, it is that of the folder chosen in the browser, or of the ZIP. A single ZIP is
// unpacked. Hidden files stay out (wanted).
func (s *Service) Take(lane, name string, next func() (Upload, error)) (string, error) {
	if !s.Writes() {
		return "", ErrReadOnly
	}
	if !slices.Contains(listed, lane) && !slices.Contains(s.rules.Books, lane) {
		return "", ErrNoLane
	}
	file, err := next()
	if errors.Is(err, io.EOF) {
		return "", ErrNoMusic
	}
	if err != nil {
		return "", err
	}

	chosen, packed := sentAs(file.Path)
	if name = strings.TrimSpace(name); name == "" {
		name = chosen
	}
	if name == "" && packed {
		name = strings.TrimSpace(file.Path[:len(file.Path)-len(zipExt)])
	}
	if name == "" {
		return "", unnamed(next)
	}
	if !s.mayName(lane, name) {
		return "", fmt.Errorf("%w: %q", ErrBadName, name)
	}

	to := model.Place{Root: model.RootInbox, Rel: lane + "/" + name}
	if packed {
		err = s.changes.ReceivePacked(to, file.Data, func(put change.Put, in change.Packed) error { return unpack(put, in, next) })
		return to.Rel, ofDisk(err)
	}
	alone := func() (Upload, error) {
		more, err := next()
		if _, packed := sentAs(more.Path); err == nil && packed {
			return more, ErrOneZIP
		}
		return more, err
	}
	err = s.changes.Receive(to, func(put change.Put) error { return putAll(put, chosen, file, alone) })
	return to.Rel, ofDisk(err)
}

// mayName says whether a folder of a lane may have this name. In a lane of the
// music it must not be the one of a library of audiobooks.
func (s *Service) mayName(lane, name string) bool {
	if strings.Contains(name, "/") || !usable(name) || hidden(name) {
		return false
	}
	return !slices.Contains(listed, lane) || !s.rules.ForBooks(lane+"/"+name)
}

// sentAs tells from the first file how an album comes: chosen is the folder
// chosen in the browser, "" for single files; packed means a ZIP by itself.
func sentAs(first string) (chosen string, packed bool) {
	if chosen, _, below := strings.Cut(first, "/"); below {
		return chosen, false
	}
	return "", strings.EqualFold(path.Ext(first), zipExt)
}

// unnamed says why single files without a name are refused: a ZIP among them
// has one, but comes alone.
func unnamed(next func() (Upload, error)) error {
	for {
		file, err := next()
		if errors.Is(err, io.EOF) {
			return ErrNoName
		}
		if err != nil {
			return err
		}
		if _, packed := sentAs(file.Path); packed {
			return ErrOneZIP
		}
	}
}

// unpack puts the files of a ZIP, without the folders all of them lie in.
// next must have nothing more: which album would that belong to?
func unpack(put change.Put, in change.Packed, next func() (Upload, error)) error {
	if _, err := next(); err == nil {
		return ErrOneZIP
	} else if !errors.Is(err, io.EOF) {
		return err
	}
	size, err := in.Seek(0, io.SeekEnd)
	if err != nil {
		return err
	}
	packed, err := unzip.Open(in, size)
	if err != nil {
		return err
	}
	names := packed.Names()
	if len(names) == 0 {
		return ErrNoMusic
	}

	var shown []string // what stays out says nothing of the folders
	for _, name := range names {
		if !usable(name) {
			return fmt.Errorf("%w: %q", ErrBadName, name)
		}
		if comes, err := wanted(name); err == nil && comes {
			shown = append(shown, name)
		}
	}
	above := unzip.Above(shown)
	var open io.Closer
	i := -1
	each := func() (Upload, error) {
		if open != nil {
			if err := open.Close(); err != nil {
				return Upload{}, err
			}
			open = nil
		}
		if i++; i == len(names) {
			return Upload{}, io.EOF
		}
		file, err := packed.File(i)
		if err != nil {
			return Upload{}, err
		}
		open = file
		return Upload{Path: names[i], Data: file}, nil
	}
	first, err := each()
	if err != nil {
		return err
	}
	return putAll(put, strings.TrimSuffix(above, "/"), first, each)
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
	if !scan.Music(rel) || model.AppleDouble(file) {
		return false, nil
	}
	if hidden(folder) || strings.HasPrefix(file, model.OwnPrefix) {
		return false, fmt.Errorf("%w: %q", ErrBadName, rel)
	}
	return true, nil
}
