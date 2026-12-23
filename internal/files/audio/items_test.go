package audio

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"kontor/internal/model"
)

func box(kind string, parts ...string) string {
	body := ""
	for _, part := range parts {
		body += part
	}
	return string(binary.BigEndian.AppendUint32(nil, uint32(boxHead+len(body)))) + kind + body
}

// The tags are found with and without the version of "meta", and before the
// zeros that may end "udta".
func TestItems(t *testing.T) {
	const version = "\x00\x00\x00\x00"
	tags := box("hdlr", version) + box("ilst", box("\xa9nam", box("data", "\x00\x00\x00\x01", version, "One")), box(ownItem, box("mean", version, "com.apple.iTunes"), box("name", version, "iTunNORM"), box("data", "\x00\x00\x00\x01", version, "x")))
	for name, meta := range map[string]string{"mp4": version + tags, "quicktime": tags} {
		for _, end := range []string{"", version} {
			path := filepath.Join(t.TempDir(), "x.m4a")
			if err := os.WriteFile(path, []byte(box("ftyp", "M4A ")+box("moov", box("udta", box("meta", meta), end))), 0o644); err != nil {
				t.Fatal(err)
			}
			want := map[string][]string{"\xa9nam": {"One"}, ownPrefix + "iTunNORM": {"1 x"}}
			if got, err := items(path); err != nil || !reflect.DeepEqual(got, want) {
				t.Errorf("%s, end %q: %q %v", name, end, got, err)
			}
		}
	}
}

// m4a writes a file with these items and nothing else.
func m4a(t *testing.T, items ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "x.m4a")
	data := box("ftyp", "M4A ") + box("moov", box("udta", box("meta", "\x00\x00\x00\x00", box("hdlr", "x"), box("ilst", items...))))
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// value is the data of an item: kind 1 is text, 0 a number.
func value(kind byte, content string) string {
	return box("data", string([]byte{0, 0, 0, kind}), "\x00\x00\x00\x00", content)
}

func own(name string) string {
	return box(ownItem, box("mean", "\x00\x00\x00\x00com.apple.iTunes"), box("name", "\x00\x00\x00\x00", name), value(1, "x"))
}

// The number of a genre becomes its name, which loses nothing. A message
// names the tag as the owner's file does, or as Kontor's pages do.
func TestOddItem(t *testing.T) {
	title := box("\xa9nam", value(1, "One"))
	for name, c := range map[string]struct {
		before, after []string
		want          string
	}{
		"genre as number":   {[]string{title, box("gnre", value(0, "\x00\x12"))}, []string{title, box("\xa9gen", value(1, "Rock"))}, ""},
		"number, then text": {[]string{box("gnre", value(0, "\x00\x12")), box("\xa9gen", value(1, "Synthwave"))}, []string{box("\xa9gen", value(1, "Rock"))}, "GENRE"},
		"text, then number": {[]string{box("\xa9gen", value(1, "Synthwave")), box("gnre", value(0, "\x00\x12"))}, []string{box("\xa9gen", value(1, "Synthwave"))}, "GENRE"},
		"small letters":     {[]string{own("iTunNORM")}, []string{own("iTunNORM"), own("ITUNNORM")}, "iTunNORM"},
		"other name":        {[]string{own("MUSICBRAINZ_ALBUMID")}, []string{own("MUSICBRAINZ_ALBUMID"), own("MusicBrainz Album Id")}, "MUSICBRAINZ_ALBUMID"},
		"own date":          {[]string{own("DATE")}, []string{own("DATE"), box("\xa9day", value(1, "x"))}, "DATE"},
		"code lost":         {[]string{title}, nil, "TITLE"},
		"name lost":         {[]string{own("M\xf6")}, []string{own("")}, "M?"},
	} {
		got, err := OddItem(m4a(t, c.before...), m4a(t, c.after...), model.Tags{"ARTIST": {"x"}}, nil)
		if err != nil || got != c.want {
			t.Errorf("%s: %q %v, want %q", name, got, err, c.want)
		}
	}
}
