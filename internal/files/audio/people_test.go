package audio

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"unicode/utf16"
)

func wide(text string, order binary.AppendByteOrder) (out []byte) {
	for _, unit := range utf16.Encode([]rune(text)) {
		out = order.AppendUint16(out, unit)
	}
	return out
}

func TestRoles(t *testing.T) {
	head := func(version, flags byte, size int) []byte {
		return []byte{'I', 'D', '3', version, 0, flags, 0, 0, byte(size >> 7), byte(size & 0x7f)}
	}
	tag := func(version, flags byte, body ...[]byte) []byte {
		all := slices.Concat(body...)
		return slices.Concat(head(version, flags, len(all)), all)
	}
	frame := func(name string, flag byte, text []byte) []byte {
		size := []byte{0, 0, 0, byte(len(text))}
		if len(name) == 3 {
			return slices.Concat([]byte(name), size[1:], text)
		}
		return slices.Concat([]byte(name), size, []byte{0, flag}, text)
	}
	plain := []byte("\x00Mix\x00Al\x00violin\x00J\xfcrgen\x00")
	title := frame("TIT2", 0, []byte("\x00x"))
	want := []string{"mix", "violin"}

	for name, c := range map[string]struct {
		data []byte
		want []string
	}{
		"2.2":            {tag(2, 0, frame("IPL", 0, plain)), want},
		"2.3":            {tag(3, 0, title, frame("IPLS", 0, plain)), want},
		"2.4, two lists": {tag(4, 0, frame("TIPL", 0, []byte("\x03mix\x00Al")), frame("TMCL", 0, []byte("\x03violin\x00曲"))), want},
		"little endian":  {tag(3, 0, frame("IPLS", 0, append([]byte{1}, wide("\ufeffmix\x00\ufeffAl\x00\ufeffviolin\x00\ufeffB", binary.LittleEndian)...))), want},
		"big endian":     {tag(4, 0, frame("TIPL", 0, append([]byte{2}, wide("mix\x00Al\x00violin\x00B", binary.BigEndian)...))), want},
		"extended 2.3":   {tag(3, 0x40, []byte{0, 0, 0, 6, 0, 0, 0, 0, 0, 0}, frame("IPLS", 0, plain)), want},
		"extended 2.4":   {tag(4, 0x40, []byte{0, 0, 0, 6, 1, 0}, frame("TIPL", 0, plain)), want},
		"unsync 2.3":     {tag(3, 0x80, frame("IPLS", 0, plain)), want},
		"length 2.4":     {tag(4, 0, frame("TIPL", 1, append([]byte{0, 0, 0, 9}, plain...))), want},
		"padding":        {tag(4, 0, frame("TIPL", 0, plain), make([]byte, 50)), want},
		"frame too long": {tag(4, 0, []byte("TIPL\x00\x00\x01\x00\x00\x00abc")), nil},
		"no people":      {tag(4, 0, title), nil},
		"no tag":         {[]byte{0xff, 0xfb, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}, nil},
		"tiny":           {[]byte("ID3"), nil},
	} {
		path := filepath.Join(t.TempDir(), "x.mp3")
		if err := os.WriteFile(path, c.data, 0o644); err != nil {
			t.Fatal(err)
		}
		if got, err := Roles(path); err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %q %v", name, got, err)
		}
	}
}
