package audio

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"reflect"
	"testing"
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
