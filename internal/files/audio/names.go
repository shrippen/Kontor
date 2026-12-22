package audio

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
)

// itemPath leads to the tags of an M4A file. One that Kontor does not know
// by a code of four letters has a box of its own:
//
//	moov ─► udta ─► meta ─► ilst ─► "----" ─► mean "com.apple.iTunes"
//	                                      ├─► name "iTunNORM"
//	                                      └─► data
var itemPath = []string{"moov", "udta", "meta", "ilst"}

const (
	ownItem = "----"
	// versionBytes come first in the boxes "meta", "mean" and "name".
	versionBytes = 4
)

// OddName returns the name of a tag in the M4A file from that writing the
// file to has damaged, or would, or "". TagLib writes every name in
// capitals: "iTunNORM" gets an "ITUNNORM" beside it. A name with an umlaut
// it doubles or loses. Other formats have no such names.
func OddName(from, to string) (string, error) {
	before, err := itemNames(from)
	if err != nil || len(before) == 0 {
		return "", err
	}
	after, err := itemNames(to)
	if err != nil {
		return "", err
	}
	for _, name := range before {
		upper := strings.ToUpper(name)
		foreign := strings.ContainsFunc(name, func(r rune) bool { return r > unicode.MaxASCII })
		if foreign || (upper != name && slices.Contains(after, upper)) {
			return strings.ToValidUTF8(name, "?"), nil
		}
	}
	return "", nil
}

// itemNames returns the names of the tags an M4A file has in boxes of
// their own.
func itemNames(path string) ([]string, error) {
	if ext := strings.ToLower(filepath.Ext(path)); ext != ".m4a" && ext != ".alac" {
		return nil, nil
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	src := source{file: file, size: info.Size()}
	return src.itemNames(0, src.size, itemPath)
}

// itemNames walks down the path from the boxes between start and end.
func (s source) itemNames(start, end int64, path []string) ([]string, error) {
	var out []string
	err := s.boxes(start, end, func(kind string, start, end int64) error {
		switch {
		case len(path) == 0 && kind == ownItem:
			name, err := s.itemName(start, end)
			out = append(out, name)
			return err
		case len(path) == 0 || kind != path[0]:
			return nil
		case kind == "meta" && !s.bare(start):
			start += versionBytes
		}
		below, err := s.itemNames(start, end, path[1:])
		out = append(out, below...)
		return err
	})
	return out, err
}

// bare says whether a "meta" box starts with a box at once: QuickTime
// leaves out the version.
func (s source) bare(start int64) bool {
	head, err := s.at(start, boxHead)
	return err == nil && string(head[versionBytes:]) == "hdlr"
}

// itemName reads the name of one tag.
func (s source) itemName(start, end int64) (name string, err error) {
	err = s.boxes(start, end, func(kind string, start, end int64) error {
		if kind != "name" || end-start < versionBytes {
			return nil
		}
		text, err := s.at(start+versionBytes, int(end-start-versionBytes))
		name = string(text)
		return err
	})
	return name, err
}
