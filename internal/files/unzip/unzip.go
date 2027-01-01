// Package unzip reads an album packed as a ZIP. It writes nothing: it names
// the files and gives what they hold. A ZIP comes from anywhere, so it may be
// damaged, or made to fill the disk.
package unzip

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"

	"kontor/internal/model"
)

var (
	// ErrDamaged means it is no ZIP, or one that cannot be read to its end.
	ErrDamaged = errors.New("the ZIP is damaged or packed in an unknown way")
	// ErrLocked means its files need a password.
	ErrLocked = errors.New("the ZIP has a password")
	// ErrTooBig means it holds more than an album could.
	ErrTooBig = errors.New("the ZIP holds too much")
)

const (
	maxFiles = 10_000
	maxBytes = 50 << 30
	// A list of maxFiles long names is far smaller. More would only fill the
	// memory, as all of it is read before the files are counted.
	maxList = 16 << 20
	// Sound shrinks to half at best. What grows more than this, and beyond
	// what silence and pictures may, was made to fill the disk.
	maxGrowth  = 20
	freeGrowth = 1 << 30
)

const (
	// lockedFlag marks a file that needs a password.
	lockedFlag = 1
	// Systems that made a ZIP (the upper byte of CreatorVersion) and may
	// have put a backslash between folders.
	madeByDOS  = 0
	madeByNTFS = 10
	// macFolder holds what macOS keeps beside the files: no music.
	macFolder = "__MACOSX/"
)

// Archive is an open ZIP.
type Archive struct {
	files []*zip.File
	names []string
	left  int64 // bytes that may still come out
}

// Open reads the list of files. Names are as the owner should see them, with
// "/" between folders; whether they may be used is for the caller to say.
func Open(from io.ReaderAt, size int64) (*Archive, error) {
	if many, err := claimsTooMany(from, size); err != nil {
		return nil, err
	} else if many {
		return nil, ErrTooBig
	}
	list := &budget{from: from, left: maxList}
	in, err := zip.NewReader(list, size)
	switch {
	case list.spent:
		return nil, ErrTooBig
	case errors.Is(err, zip.ErrInsecurePath): // the caller looks at each name
	case err != nil:
		return nil, fmt.Errorf("%w: %w", ErrDamaged, err)
	}
	list.off = true

	a := &Archive{left: min(maxBytes, max(freeGrowth, size*maxGrowth))}
	seen := map[string]bool{}
	var sum uint64
	for _, f := range in.File {
		name := nameOf(f)
		if strings.HasSuffix(name, "/") || strings.HasPrefix(name, macFolder) {
			continue
		}
		if f.Flags&lockedFlag != 0 {
			return nil, ErrLocked
		}
		// A link could lead out of the inbox.
		if !f.Mode().IsRegular() || seen[name] {
			return nil, fmt.Errorf("%w: %q is a link or there twice", ErrDamaged, name)
		}
		seen[name] = true
		a.files, a.names = append(a.files, f), append(a.names, name)
		if sum += f.UncompressedSize64; len(a.files) > maxFiles || f.UncompressedSize64 > maxBytes || sum > uint64(a.left) {
			return nil, ErrTooBig
		}
	}
	return a, nil
}

// Names lists the files in the order of the ZIP.
func (a *Archive) Names() []string { return a.names }

// File opens the i-th file. What it holds is checked while it is read.
func (a *Archive) File(i int) (io.ReadCloser, error) {
	in, err := a.files[i].Open()
	if err != nil {
		return nil, fmt.Errorf("%w: %q: %w", ErrDamaged, a.names[i], err)
	}
	return &file{ReadCloser: in, of: a, name: a.names[i]}, nil
}

// file counts what comes out: the sizes in the list may be lies.
type file struct {
	io.ReadCloser
	of   *Archive
	name string
}

func (f *file) Read(p []byte) (int, error) {
	n, err := f.ReadCloser.Read(p)
	if f.of.left -= int64(n); f.of.left < 0 {
		return 0, ErrTooBig
	}
	if err != nil && err != io.EOF {
		err = fmt.Errorf("%w: %q: %w", ErrDamaged, f.name, err)
	}
	return n, err
}

// nameOf is the name of a file. One that is not UTF-8 is from an older Windows
// program, which writes ü, é and ø in code page 850.
func nameOf(f *zip.File) string {
	name := f.Name
	if !utf8.ValidString(name) {
		// Every byte has a letter there, so this cannot fail.
		name, _ = charmap.CodePage850.NewDecoder().String(name)
	}
	if by := f.CreatorVersion >> 8; by == madeByDOS || by == madeByNTFS {
		name = strings.ReplaceAll(name, `\`, "/")
	}
	return name
}

// Above is the folder all the names lie in, as "Fog/", or "" without one:
// many a ZIP holds one folder with the album in it.
func Above(names []string) string {
	if len(names) == 0 {
		return ""
	}
	above := path.Dir(names[0])
	for _, name := range names[1:] {
		for above != "." && !model.LiesBelow(name, above) {
			above = path.Dir(above)
		}
	}
	if above == "." || above == "/" {
		return ""
	}
	return above + "/"
}

// budget refuses to read more than its bytes, until it is off.
type budget struct {
	from  io.ReaderAt
	left  int64
	spent bool
	off   bool
}

func (b *budget) ReadAt(p []byte, at int64) (int, error) {
	if b.off {
		return b.from.ReadAt(p, at)
	}
	if b.left -= int64(len(p)); b.left < 0 {
		b.spent = true
		return 0, ErrTooBig
	}
	return b.from.ReadAt(p, at)
}
