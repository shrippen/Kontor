package audio

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func box(kind string, parts ...string) string {
	body := ""
	for _, part := range parts {
		body += part
	}
	return string(binary.BigEndian.AppendUint32(nil, uint32(boxHead+len(body)))) + kind + body
}

// The names are found with and without the version of "meta", and before the
// zeros that may end "udta".
func TestItemNames(t *testing.T) {
	const version = "\x00\x00\x00\x00"
	items := box("hdlr", version) + box("ilst", box("\xa9nam", "x"), box(ownItem, box("mean", version, "com.apple.iTunes"), box("name", version, "iTunNORM"), box("data", version)))
	for name, meta := range map[string]string{"mp4": version + items, "quicktime": items} {
		for _, end := range []string{"", version} {
			path := filepath.Join(t.TempDir(), "x.m4a")
			if err := os.WriteFile(path, []byte(box("ftyp", "M4A ")+box("moov", box("udta", box("meta", meta), end))), 0o644); err != nil {
				t.Fatal(err)
			}
			if got, err := itemNames(path); err != nil || !slices.Equal(got, []string{"iTunNORM"}) {
				t.Errorf("%s, end %q: %q %v", name, end, got, err)
			}
		}
	}
}
