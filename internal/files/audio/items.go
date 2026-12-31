package audio

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"kontor/internal/model"
)

// itemPath leads to the tags of an M4A file. Each is a box named by a code of
// four letters, or a box of its own with a name in words:
//
//	moov ─► udta ─► meta ─► ilst ─┬─► "©nam" ─► data: type, locale, "One"
//	                              └─► "----" ─┬─► mean "com.apple.iTunes"
//	                                          ├─► name "iTunNORM"
//	                                          └─► data
var itemPath = []string{"moov", "udta", "meta", "ilst"}

const (
	ownItem = "----"
	// ownPrefix starts the names of nearly all items with words.
	ownPrefix = ownItem + ":com.apple.iTunes:"
	// PictureItem holds the embedded pictures.
	PictureItem = "covr"
	genreCode   = "gnre" // a number for "©gen"
	genreItem   = "\xa9gen"
	// versionBytes come first in the boxes "meta", "mean" and "name".
	versionBytes = 4
	// dataHead is the type and the locale of a value.
	dataHead = 8
	// typeBytes come first in it.
	typeBytes = 4
	// pairBytes hold a number and a total; what follows is empty.
	pairBytes = 6
	// longValue is the size from which only the checksum of a value is kept.
	longValue = 4 << 10
	// longName is more than the name of an item may have.
	longName = 64 << 10
)

// itemNames are the items TagLib keeps a tag in, where that is not an own
// item with the name of the tag.
var itemNames = map[string]string{
	"TITLE": "\xa9nam", "ARTIST": "\xa9ART", "ALBUM": "\xa9alb", "COMMENT": "\xa9cmt", "GENRE": genreItem,
	"DATE": "\xa9day", "COMPOSER": "\xa9wrt", "GROUPING": "\xa9grp", "ALBUMARTIST": "aART",
	"TRACKNUMBER": "trkn", "DISCNUMBER": "disk", "COMPILATION": "cpil", "BPM": "tmpo", "COPYRIGHT": "cprt",
	"LYRICS": "\xa9lyr", "ENCODING": "\xa9too", "ENCODEDBY": "\xa9enc",
	"ALBUMSORT": "soal", "ALBUMARTISTSORT": "soaa", "ARTISTSORT": "soar", "TITLESORT": "sonm",
	"COMPOSERSORT": "soco", "SHOWSORT": "sosn",
	"SHOWWORKMOVEMENT": "shwm", "GAPLESSPLAYBACK": "pgap", "PODCAST": "pcst", "PODCASTCATEGORY": "catg",
	"PODCASTDESC": "desc", "PODCASTID": "egid", "PODCASTURL": "purl",
	"TVEPISODE": "tves", "TVEPISODEID": "tven", "TVNETWORK": "tvnn", "TVSEASON": "tvsn", "TVSHOW": "tvsh",
	"WORK": "\xa9wrk", "MOVEMENTNAME": "\xa9mvn", "MOVEMENTNUMBER": "\xa9mvi", "MOVEMENTCOUNT": "\xa9mvc", "OWNER": "ownr",
	"MUSICBRAINZ_TRACKID":        ownPrefix + "MusicBrainz Track Id",
	"MUSICBRAINZ_ARTISTID":       ownPrefix + "MusicBrainz Artist Id",
	"MUSICBRAINZ_ALBUMID":        ownPrefix + "MusicBrainz Album Id",
	"MUSICBRAINZ_ALBUMARTISTID":  ownPrefix + "MusicBrainz Album Artist Id",
	"MUSICBRAINZ_RELEASEGROUPID": ownPrefix + "MusicBrainz Release Group Id",
	"MUSICBRAINZ_RELEASETRACKID": ownPrefix + "MusicBrainz Release Track Id",
	"MUSICBRAINZ_WORKID":         ownPrefix + "MusicBrainz Work Id",
	"RELEASECOUNTRY":             ownPrefix + "MusicBrainz Album Release Country",
	"RELEASESTATUS":              ownPrefix + "MusicBrainz Album Status",
	"RELEASETYPE":                ownPrefix + "MusicBrainz Album Type",
}

// OddItem returns the name of a tag of the M4A file from that the file to,
// which got these tags, has changed, lost or doubled without being asked, or
// "". TagLib does that to names with small letters or an umlaut, to values
// that are no text, and to names it keeps elsewhere: beside an own item
// "MUSICBRAINZ_ALBUMID" it writes "MusicBrainz Album Id". Other formats have
// no items. The items named in dropped are meant to be gone.
func OddItem(from, to string, tags model.Tags, dropped []string) (string, error) {
	before, err := items(from)
	if err != nil {
		return "", err
	}
	for _, name := range dropped {
		delete(before, name)
	}
	after, err := items(to)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrSound, err)
	}

	// TagLib turns the number of a genre into its name. Beside a genre as
	// text it keeps only one of the two.
	_, coded := before[genreCode]
	_, worded := before[genreItem]
	if coded && worded {
		return model.TagGenre, nil
	}
	if coded {
		for _, side := range []map[string][]string{before, after} {
			delete(side, genreCode)
			delete(side, genreItem)
		}
	}

	asked := map[string]bool{}
	for tag := range tags {
		asked[itemOf(tag)] = true
	}
	names := maps.Clone(before)
	maps.Copy(names, after)
	for _, name := range slices.Sorted(maps.Keys(names)) {
		_, twin := tags[strings.ToUpper(strings.TrimPrefix(name, ownPrefix))]
		switch {
		case asked[name]:
		case strings.HasPrefix(name, ownPrefix) && twin && len(after[name]) > 0:
			return itemTitle(name, before), nil // the asked tag stands beside it
		case !slices.Equal(before[name], after[name]):
			return itemTitle(name, before), nil
		}
	}
	return "", nil
}

// itemOf is the item TagLib keeps a tag in.
func itemOf(tag string) string {
	tag = strings.ToUpper(tag)
	if name, known := itemNames[tag]; known {
		return name
	}
	return ownPrefix + tag
}

// itemTitle is the name of an item for a message: the one of the item of the
// original it came from, or of the tag that Kontor shows. It is never "":
// TagLib may have lost the words of a name.
func itemTitle(name string, before map[string][]string) string {
	if _, there := before[name]; !there {
		for _, old := range slices.Sorted(maps.Keys(before)) {
			words, own := strings.CutPrefix(old, ownPrefix)
			if own && (itemOf(words) == name || name == ownPrefix) {
				name = old
				break
			}
		}
	}
	for tag, item := range itemNames {
		if item == name {
			return tag
		}
	}
	if name != ownPrefix {
		name = strings.TrimPrefix(name, ownPrefix)
	}
	return strings.ToValidUTF8(name, "?")
}

// mp4Formats are the extensions of MP4 files, which Hash reads as such.
var mp4Formats = []string{".m4a", ".m4b", ".alac"}

// HasItems says whether the tags of a file are items, by its extension.
func HasItems(path string) bool {
	return slices.Contains(mp4Formats, strings.ToLower(filepath.Ext(path)))
}

// freeBox is the name of a box without content, which TagLib leaves out.
const freeBox = "free"

// DropTwins takes the items out of an M4A file that have the name of one of
// these tags in another namespace than TagLib's, and returns their names: with
// "PART" goes "----:com.pilabor.tone:PART". TagLib does not touch those, but
// ffprobe, and so audiobookshelf, tells no namespaces apart. The items only
// become empty boxes: writing the tags must follow.
func DropTwins(path string, tags model.Tags) ([]string, error) {
	return drop(path, func(item string) bool { return twin(item, tags) })
}

// drop empties the unwanted items of an M4A file and returns their names;
// other formats have none.
func drop(path string, unwanted func(item string) bool) ([]string, error) {
	if !HasItems(path) {
		return nil, nil
	}
	file, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}

	var dropped []string
	src := source{file: file, size: info.Size()}
	err = src.items(0, src.size, itemPath, func(kind string, start, end int64) error {
		item := map[string][]string{}
		if err := src.item(kind, start, end, src.mark, item); err != nil {
			return err
		}
		for name := range item {
			if !unwanted(name) {
				continue
			}
			at := start - int64(len(kind))
			if head, err := src.at(at, len(kind)); err != nil || string(head) != kind {
				return fmt.Errorf("this tag has a size of 64 bits, which no tag needs: %q", name)
			}
			if err := src.empty(file, kind, start, end); err != nil {
				return err
			}
			dropped = append(dropped, name)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	return dropped, nil
}

// empty makes a box without content of the item kind, which lies from start to
// end. Its values must go too, where they come first as in "©st3": TagLib takes
// a box "free" with a value in it for a tag "free". An own item begins with
// "mean", so it needs no more.
func (s source) empty(file *os.File, kind string, start, end int64) error {
	// free writes over the name of the box whose content begins at from.
	free := func(from int64) error {
		_, err := file.WriteAt([]byte(freeBox), from-int64(len(freeBox)))
		return err
	}
	if err := free(start); err != nil || kind == ownItem {
		return err
	}
	return s.boxes(start, end, func(_ string, from, _ int64) error { return free(from) })
}

// twin says whether an item has the name of one of the tags in another
// namespace than TagLib's.
func twin(item string, tags model.Tags) bool {
	words, own := strings.CutPrefix(item, ownItem+":")
	if !own || strings.HasPrefix(item, ownPrefix) {
		return false
	}
	_, name, _ := strings.Cut(words, ":")
	_, asked := tags[strings.ToUpper(name)]
	return asked
}

// items returns the marks of the values of each tag of an MP4 file by the name
// of its item; other formats have none.
func items(path string) (map[string][]string, error) {
	if !HasItems(path) {
		return nil, nil
	}
	file, err := open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	src, out := source{file: file, size: info.Size()}, map[string][]string{}
	err = src.items(0, src.size, itemPath, func(kind string, start, end int64) error {
		return src.item(kind, start, end, src.mark, out)
	})
	if err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}

	return out, nil
}

// items walks down the path from the boxes between start and end, and calls
// each with every item it leads to.
func (s source) items(start, end int64, path []string, each func(kind string, start, end int64) error) error {
	return s.boxes(start, end, func(kind string, start, end int64) error {
		if len(path) == 0 {
			return each(kind, start, end)
		}
		if kind != path[0] {
			return nil
		}
		if kind == "meta" && !s.bare(start) {
			start += versionBytes
		}
		return s.items(start, end, path[1:], each)
	})
}

// bare says whether a "meta" box starts with a box at once: QuickTime
// leaves out the version.
func (s source) bare(start int64) bool {
	head, err := s.at(start, boxHead)
	return err == nil && string(head[versionBytes:]) == "hdlr"
}

// item adds the values of one tag that are not empty, as value reads them.
func (s source) item(kind string, start, end int64, value func(kind string, start, end int64) (string, error), out map[string][]string) error {
	var mean, name string
	var values []string
	err := s.boxes(start, end, func(part string, start, end int64) error {
		var err error
		switch {
		case part == "mean" && end-start >= versionBytes:
			mean, err = s.name(start+versionBytes, end)
		case part == "name" && end-start >= versionBytes:
			name, err = s.name(start+versionBytes, end)
		case part == "data" && end-start > dataHead:
			var one string
			one, err = value(kind, start, end)
			values = append(values, one)
		}
		return err
	})
	// DropTwins leaves the name in the box it empties.
	if kind == ownItem || kind == freeBox && name != "" {
		kind = ownItem + ":" + mean + ":" + name
	}
	if len(values) > 0 {
		out[kind] = append(out[kind], values...)
	}
	return err
}

func (s source) name(start, end int64) (string, error) {
	if end-start > longName {
		return "", ErrTags
	}
	name, err := s.at(start, int(end-start))
	return string(name), err
}

// text is the value of an item as itemValue gives it.
func (s source) text(kind string, start, end int64) (string, error) {
	content, err := s.at(start, int(end-start))
	if err != nil {
		return "", err
	}
	return itemValue(kind, content), nil
}

// mark is what two values are compared by: the text, or its checksum if it is
// long, as a file may hold more than the memory.
func (s source) mark(kind string, start, end int64) (string, error) {
	if end-start <= longValue || kind == "trkn" || kind == "disk" {
		return s.text(kind, start, min(end, start+longValue))
	}
	head, err := s.at(start, typeBytes)
	if err != nil {
		return "", err
	}

	// As itemValue: an own item counts with its type but not its locale,
	// others without the zeros in front.
	from := start + dataHead
	if kind != ownItem {
		if from, err = s.filled(from, end); err != nil {
			return "", err
		}
		if end-from <= longValue {
			rest, err := s.at(from, int(end-from))
			return string(rest), err
		}
		head = nil
	}
	sum := sha256.New()
	sum.Write(head)
	if err := s.add(sum, from, end); err != nil {
		return "", err
	}
	return fmt.Sprintf("%d bytes, %x", end-from, sum.Sum(nil)), nil
}

// filled is the place of the first byte from start to end that is not zero.
func (s source) filled(start, end int64) (int64, error) {
	for start < end {
		part, err := s.at(start, int(min(end-start, longValue)))
		if err != nil {
			return 0, err
		}
		if rest := bytes.TrimLeft(part, "\x00"); len(rest) > 0 {
			return start + int64(len(part)-len(rest)), nil
		}
		start += int64(len(part))
	}
	return end, nil
}

// itemValue is a value in a form that stays when TagLib writes it anew. It
// may give a number another width, and an item with a code the type that
// belongs to it; an own item is text only with the type of text.
func itemValue(kind string, content []byte) string {
	value := content[dataHead:]
	switch kind {
	case ownItem:
		return fmt.Sprint(binary.BigEndian.Uint32(content), " ", string(value))
	case "trkn", "disk":
		return string(value[:min(len(value), pairBytes)])
	}
	return string(bytes.TrimLeft(value, "\x00"))
}
