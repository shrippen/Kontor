package audio

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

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
	genreCode = "gnre" // a number for "©gen"
	genreItem = "\xa9gen"
	// versionBytes come first in the boxes "meta", "mean" and "name".
	versionBytes = 4
	// dataHead is the type and the locale of a value.
	dataHead = 8
	// pairBytes hold a number and a total; what follows is empty.
	pairBytes = 6
	// textType starts the value of an own item that is text, see itemValue.
	textType = "1 "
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
// no items.
func OddItem(from, to string, tags model.Tags) (string, error) {
	before, err := items(from)
	if err != nil {
		return "", err
	}
	after, err := items(to)
	if err != nil {
		return "", err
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

// WillOdd tells before the writing what OddItem finds after it, as far as
// the names and types of the tags show it.
func WillOdd(path string, tags model.Tags) (string, error) {
	now, err := items(path)
	if err != nil {
		return "", err
	}
	if len(now[genreCode]) > 0 && len(now[genreItem]) > 0 {
		return model.TagGenre, nil
	}

	asked := map[string]bool{}
	for tag := range tags {
		asked[itemOf(tag)] = true
	}
	for _, name := range slices.Sorted(maps.Keys(now)) {
		words, own := strings.CutPrefix(name, ownPrefix)
		if own && !asked[name] && !stays(name, words, now[name]) {
			return itemTitle(name, now), nil
		}
	}
	return "", nil
}

// stays says whether TagLib writes an own item back as it is: under a name
// it knows or keeps, and only text.
func stays(name, words string, values []string) bool {
	known := slices.Contains(slices.Collect(maps.Values(itemNames)), name)
	kept := itemOf(words) == name && !strings.ContainsFunc(words, func(r rune) bool { return r > unicode.MaxASCII || r == ':' })
	isText := func(value string) bool { return strings.HasPrefix(value, textType) }
	return (known || kept) && !slices.ContainsFunc(values, func(value string) bool { return !isText(value) })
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

// items returns the values of each tag of an MP4 file by the name of its
// item; other formats have none.
func items(path string) (map[string][]string, error) {
	if !slices.Contains(mp4Formats, strings.ToLower(filepath.Ext(path))) {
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
	src, out := source{file: file, size: info.Size()}, map[string][]string{}
	if err := src.items(0, src.size, itemPath, out); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}

	return out, nil
}

// items walks down the path from the boxes between start and end, and adds
// the values it leads to.
func (s source) items(start, end int64, path []string, out map[string][]string) error {
	return s.boxes(start, end, func(kind string, start, end int64) error {
		if len(path) == 0 {
			return s.item(kind, start, end, out)
		}
		if kind != path[0] {
			return nil
		}
		if kind == "meta" && !s.bare(start) {
			start += versionBytes
		}
		return s.items(start, end, path[1:], out)
	})
}

// bare says whether a "meta" box starts with a box at once: QuickTime
// leaves out the version.
func (s source) bare(start int64) bool {
	head, err := s.at(start, boxHead)
	return err == nil && string(head[versionBytes:]) == "hdlr"
}

// item adds the values of one tag that are not empty.
func (s source) item(kind string, start, end int64, out map[string][]string) error {
	var mean, name string
	var values []string
	err := s.boxes(start, end, func(part string, start, end int64) error {
		content, err := s.at(start, int(end-start))
		switch {
		case err != nil:
			return err
		case part == "mean" && len(content) >= versionBytes:
			mean = string(content[versionBytes:])
		case part == "name" && len(content) >= versionBytes:
			name = string(content[versionBytes:])
		case part == "data" && len(content) > dataHead:
			values = append(values, itemValue(kind, content))
		}
		return nil
	})
	if kind == ownItem {
		kind += ":" + mean + ":" + name
	}
	if len(values) > 0 {
		out[kind] = append(out[kind], values...)
	}
	return err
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
