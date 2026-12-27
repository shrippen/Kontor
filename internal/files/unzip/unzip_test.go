package unzip

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"slices"
	"testing"
)

type entry struct {
	head zip.FileHeader
	data []byte
}

func packed(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var out bytes.Buffer
	w := zip.NewWriter(&out)
	for _, e := range entries {
		e.head.Method = zip.Deflate
		to, err := w.CreateHeader(&e.head)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := to.Write(e.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func named(name string) entry {
	return entry{zip.FileHeader{Name: name, NonUTF8: true}, []byte("one")}
}

func open(data []byte) (*Archive, error) { return Open(bytes.NewReader(data), int64(len(data))) }

// Names come as they were given: UTF-8 with or without its mark, or code page
// 850 of older Windows programs, which may also write a backslash.
func TestNames(t *testing.T) {
	unix := named(`AC\DC.flac`)
	unix.head.CreatorVersion = 3 << 8
	a, err := open(packed(t, named("K\x81hl/B\x9brge.flac"), named("Kühl/01.flac"), named(`CD1\02.flac`), unix,
		entry{head: zip.FileHeader{Name: "CD2/"}}, named("__MACOSX/Kühl/._01.flac")))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"Kühl/Børge.flac", "Kühl/01.flac", "CD1/02.flac", `AC\DC.flac`}; !slices.Equal(a.Names(), want) {
		t.Errorf("%q, want %q", a.Names(), want)
	}
}

func TestAbove(t *testing.T) {
	for want, names := range map[string][]string{
		"Fog/":     {"Fog/CD1/1.flac", "Fog/CD2/1.flac"},
		"Ann/Fog/": {"Ann/Fog/1.flac", "Ann/Fog/CD2/1.flac"},
		"":         {"Fog/1.flac", "Fog & Sea/1.flac"},
	} {
		if got := Above(names); got != want {
			t.Errorf("%q: %q, want %q", names, got, want)
		}
	}
	if got := Above([]string{"1.flac", "Fog/2.flac"}); got != "" {
		t.Errorf("a file beside the folder: %q", got)
	}
}

// What is no album, or cannot be read, is refused before anything comes out.
func TestOpenRefuses(t *testing.T) {
	link := named("01.flac")
	link.head.SetMode(fs.ModeSymlink | 0o777)
	locked := packed(t, named("01.flac"))
	for _, mark := range []string{"PK\x03\x04", "PK\x01\x02"} {
		at := bytes.Index(locked, []byte(mark)) + 6
		if mark == "PK\x01\x02" {
			at += 2
		}
		locked[at] |= lockedFlag
	}
	var many []entry
	for i := range maxFiles + 1 {
		many = append(many, entry{head: zip.FileHeader{Name: fmt.Sprint(i)}})
	}
	whole := packed(t, named("01.flac"))

	for name, c := range map[string]struct {
		data []byte
		want error
	}{
		"no ZIP":                 {[]byte("Fog & Sea"), ErrDamaged},
		"torn":                   {whole[:len(whole)-10], ErrDamaged},
		"link":                   {packed(t, link), ErrDamaged},
		"twice":                  {packed(t, named("01.flac"), named("01.flac")), ErrDamaged},
		"locked":                 {locked, ErrLocked},
		"many":                   {packed(t, many...), ErrTooBig},
		"grows":                  {told(packed(t, named("a")), 24, freeGrowth+1), ErrTooBig},
		"claims":                 {claimed(whole, 40_000), ErrTooBig},
		"claims before more":     {append(claimed(whole, 40_000), make([]byte, 66_000)...), ErrTooBig},
		"claims in the long end": {longClaim(whole, 40_000), ErrTooBig},
	} {
		if _, err := open(c.data); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
}

// told sets a number of 4 bytes in the entry of the list.
func told(data []byte, at int, value uint32) []byte {
	binary.LittleEndian.PutUint32(data[bytes.Index(data, []byte("PK\x01\x02"))+at:], value)
	return data
}

// claimed has the end of the ZIP name more files than there are: room for them
// would be made before one is read.
func claimed(data []byte, files uint16) []byte {
	data = append(make([]byte, 40_000*30), data...) // so many could be in it
	binary.LittleEndian.PutUint16(data[bytes.LastIndex(data, []byte("PK\x05\x06"))+10:], files)
	return data
}

// longClaim is claimed with the longer end that big ZIPs have.
func longClaim(data []byte, files uint64) []byte {
	data = append(make([]byte, 40_000*30), data...)
	at := bytes.LastIndex(data, []byte("PK\x05\x06"))
	end := slices.Clone(data[at:])
	binary.LittleEndian.PutUint16(end[10:], 0xffff)

	long := append([]byte("PK\x06\x06"), make([]byte, 52)...)
	binary.LittleEndian.PutUint64(long[32:], files)
	place := append([]byte("PK\x06\x07"), make([]byte, 16)...)
	binary.LittleEndian.PutUint64(place[8:], uint64(at))
	return slices.Concat(data[:at], long, place, end)
}

// A long list is not read into the memory.
func TestOpenLongList(t *testing.T) {
	var entries []entry
	for i := range 400 {
		entries = append(entries, entry{head: zip.FileHeader{Name: fmt.Sprint(i), Extra: append([]byte{0xFE, 0xCA, 0x58, 0xEA}, make([]byte, 60_000)...)}})
	}
	if _, err := open(packed(t, entries...)); !errors.Is(err, ErrTooBig) {
		t.Errorf("%v", err)
	}
}

// Damage inside a file, and more in it than the list says, show while reading.
func TestFileDamaged(t *testing.T) {
	data := packed(t, entry{zip.FileHeader{Name: "a"}, bytes.Repeat([]byte("sea and fog "), 100)})
	data[len("PK\x03\x04")+30]++
	a, err := open(data)
	if err != nil {
		t.Fatal(err)
	}
	in, err := a.File(0)
	if err == nil {
		_, err = io.ReadAll(in)
	}
	if !errors.Is(err, ErrDamaged) {
		t.Errorf("damaged: %v", err)
	}

	a, err = open(packed(t, named("a")))
	if err != nil {
		t.Fatal(err)
	}
	a.left = 1
	if in, err = a.File(0); err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadAll(in); !errors.Is(err, ErrTooBig) {
		t.Errorf("too much: %v", err)
	}
}
