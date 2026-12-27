package scan_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"go.senan.xyz/taglib"

	"kontor/internal/files"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/testkit"
)

// sample is a silent file of testkit, as bytes.
func sample(t *testing.T, ext string) []byte {
	t.Helper()
	file := filepath.Join(t.TempDir(), "x"+ext)
	testkit.Audio(t, file, model.Tags{"TITLE": {"One"}})
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// id3 is an ID3v2 tag of n bytes of padding.
func id3(n int) []byte {
	head := []byte{'I', 'D', '3', 4, 0, 0, byte(n >> 21 & 0x7f), byte(n >> 14 & 0x7f), byte(n >> 7 & 0x7f), byte(n & 0x7f)}
	return append(head, make([]byte, n)...)
}

// adts are two frames of AAC, each of length bytes.
func adts(length int) []byte {
	frame := make([]byte, length)
	copy(frame, []byte{0xff, 0xf1, 0x50, 0x80 | byte(length>>11), byte(length >> 3), byte(length<<5) | 0x1f, 0xfc})
	return append(append([]byte{}, frame...), frame...)
}

// oggOf is the first page of an Ogg stream whose first packet begins so.
func oggOf(packet string) []byte {
	head := make([]byte, 27)
	copy(head, "OggS")
	head[26] = 1
	return append(append(head, byte(len(packet))), packet...)
}

// Each format is told by how it begins, whatever the file is named.
func TestFormat(t *testing.T) {
	// MPEG 1 layer III, 128 kbit/s, 44.1 kHz: a frame of 417 bytes.
	frame := make([]byte, 417)
	binary.BigEndian.PutUint32(frame, 0xfffb9000)
	mp3 := append(append([]byte{}, frame...), frame...)

	cases := map[string]struct {
		data []byte
		want model.FileFormat
	}{
		"flac":               {sample(t, ".flac"), model.FormatFLAC},
		"mp3":                {sample(t, ".mp3"), model.FormatMP3},
		"mp3 without ID3":    {mp3, model.FormatMP3},
		"m4a":                {sample(t, ".m4a"), model.FormatMP4},
		"vorbis":             {sample(t, ".ogg"), model.FormatVorbis},
		"opus":               {sample(t, ".opus"), model.FormatOpus},
		"flac in ogg":        {oggOf("\x7fFLAC\x01\x00"), model.FormatOggFLAC},
		"wav":                {sample(t, ".wav"), model.FormatWAV},
		"aiff":               {sample(t, ".aiff"), model.FormatAIFF},
		"wma":                {sample(t, ".wma"), model.FormatWMA},
		"ape":                {[]byte("MAC \x96\x0f\x00\x00"), model.FormatAPE},
		"wavpack":            {[]byte("wvpk\x0c\x02\x00\x00"), model.FormatWavPack},
		"musepack 8":         {[]byte("MPCKSH"), model.FormatMPC},
		"musepack 7":         {[]byte("MP+\x07"), model.FormatMPC},
		"dsf":                {[]byte("DSD \x1c\x00"), model.FormatDSF},
		"aac":                {adts(200), model.FormatAAC},
		"ID3 before flac":    {append(id3(5000), sample(t, ".flac")...), model.FormatFLAC},
		"two ID3 before aac": {append(append(id3(10), id3(20)...), adts(100)...), model.FormatAAC},

		"mp4 moov first":       {[]byte("\x00\x00\x02\x00moov\x00\x00\x00\x6cmvhd"), model.FormatMP4},
		"mp4 wide, mdat":       {[]byte("\x00\x00\x00\x08wide\x00\x30\x00\x00mdat"), model.FormatMP4},
		"mp4 free, moov":       {[]byte("\x00\x00\x00\x08free\x00\x00\x02\x00moov"), model.FormatMP4},
		"mp4 skip, mdat":       {[]byte("\x00\x00\x00\x0cskip\x00\x00\x00\x00\x00\x30\x00\x00mdat"), model.FormatMP4},
		"mp4 mdat first":       {[]byte("\x01\xc9\xc3\x80mdat\x21\x00"), model.FormatMP4},
		"mp4 long mdat":        {[]byte("\x00\x00\x00\x01mdat\x00\x00"), model.FormatMP4},
		"text with moov":       {[]byte("the moov\x00\x00\x00\x6cmvhd"), model.FormatUnknown},
		"text with mdat":       {[]byte("the mdat of it all"), model.FormatUnknown},
		"moov without mvhd":    {[]byte("\x00\x00\x02\x00moovie night"), model.FormatUnknown},
		"wide of another size": {[]byte("\x00\x00\x00\x10wide\x00\x30\x00\x00mdat"), model.FormatUnknown},
		"free before nothing":  {[]byte("\x00\x00\x00\x08free and easy"), model.FormatUnknown},
		"mdat of no size":      {[]byte("\x00\x00\x00\x00mdat"), model.FormatUnknown},

		"empty":                 {nil, model.FormatUnknown},
		"text":                  {[]byte("Fog, the album"), model.FormatUnknown},
		"picture":               {testkit.Cover(t), model.FormatUnknown},
		"ID3 alone":             {id3(100), model.FormatUnknown},
		"ID3 cut short":         {id3(100)[:50], model.FormatUnknown},
		"one sync word":         {frame, model.FormatUnknown},
		"half a sync word":      {[]byte{0xff}, model.FormatUnknown},
		"cut flac":              {[]byte("fLa"), model.FormatUnknown},
		"cut ogg":               {[]byte("OggS\x00\x02"), model.FormatUnknown},
		"ogg of something else": {oggOf("Speex   "), model.FormatUnknown},
		"riff of video":         {[]byte("RIFF\x00\x00\x00\x00AVI LIST"), model.FormatUnknown},
		"zeros":                 {make([]byte, 8000), model.FormatUnknown},
	}
	for name, c := range cases {
		file := filepath.Join(t.TempDir(), "x.bin")
		if err := os.WriteFile(file, c.data, 0o644); err != nil {
			t.Fatal(err)
		}
		if got, err := scan.Format(file); got != c.want || err != nil {
			t.Errorf("%s: %q %v, want %q", name, got, err, c.want)
		}
	}
}

// Endings that mean the same are no mistake, and what is unknown is never wrong.
func TestFormatFits(t *testing.T) {
	for format, names := range map[model.FileFormat][]string{
		model.FormatMP4:     {"a.m4a", "a.MP4", "a.m4b", "a.alac"},
		model.FormatAIFF:    {"a.aif", "a.aiff"},
		model.FormatVorbis:  {"a.ogg", "a.oga"},
		model.FormatOpus:    {"a.opus", "a.ogg"},
		model.FormatOggFLAC: {"a.ogg", "a.oga"},
		model.FormatUnknown: {"a.mp3", "a.flac"},
	} {
		for _, name := range names {
			if !format.Fits(name) {
				t.Errorf("%q does not fit %s", format, name)
			}
		}
	}
	if model.FormatVorbis.Fits("a.opus") || model.FormatFLAC.Fits("a.mp3") {
		t.Error("a wrong ending fits")
	}
	if got := model.FormatFLAC.Rename("01. A.b.mp3"); got != "01. A.b.flac" {
		t.Errorf("renamed %q", got)
	}
}

// A misnamed file is read as what it is, and stays as it is.
func TestReadMisnamed(t *testing.T) {
	for _, names := range [][2]string{{".flac", ".mp3"}, {".m4a", ".flac"}, {".wav", ".flac"}, {".wma", ".mp3"}, {".mp3", ".wav"}} {
		is, named := names[0], names[1]
		folders := testkit.Folders(t)
		file := filepath.Join(folders[model.RootLibrary], "Fog", "1"+named)
		testkit.Audio(t, filepath.Join(folders[model.RootLibrary], "Fog", "1"+is), model.Tags{"TITLE": {"One"}})
		if err := os.Rename(filepath.Join(folders[model.RootLibrary], "Fog", "1"+is), file); err != nil {
			t.Fatal(err)
		}
		before := testkit.Tree(t, folders[model.RootLibrary])

		found, err := scan.Here(folders, model.Place{Root: model.RootLibrary, Rel: "Fog"})
		if err != nil || len(found.Tracks) != 1 {
			t.Fatalf("%s as %s: %v", is, named, err)
		}
		track := found.Tracks[0]
		if track.Problem != "" || track.Tags["TITLE"] == nil || track.Ending() != is || track.Actual == model.FormatUnknown {
			t.Errorf("%s as %s: %q %q %v %q", is, named, track.Problem, track.Actual, track.Tags, track.Ending())
		}
		if damaged, err := scan.Damaged(t.Context(), folders, model.Place{Root: model.RootLibrary, Rel: "Fog"}); err != nil || len(damaged) > 0 {
			t.Errorf("%s as %s: damaged %v %v", is, named, damaged, err)
		}
		if got := testkit.Tree(t, folders[model.RootLibrary]); len(got) != len(before) || got[file] != before[file] {
			t.Errorf("%s as %s: files changed", is, named)
		}
	}
}

// titled is an ID3v2.4 tag that names the title "Old".
func titled() []byte {
	return []byte{'I', 'D', '3', 4, 0, 0, 0, 0, 0, 14, 'T', 'I', 'T', '2', 0, 0, 0, 4, 0, 0, 3, 'O', 'l', 'd'}
}

// riffed wraps MPEG audio into RIFF WAVE, as some MP3 files are.
func riffed(tag uint16, mpeg []byte) []byte {
	out := []byte("RIFF\x00\x00\x00\x00WAVEfmt \x10\x00\x00\x00")
	out = binary.LittleEndian.AppendUint16(out, tag)
	out = append(out, make([]byte, 14)...)
	out = append(out, "data"...)
	out = binary.LittleEndian.AppendUint32(out, uint32(len(mpeg)))
	out = append(out, mpeg...)
	binary.LittleEndian.PutUint32(out[4:], uint32(len(out)-8))
	return out
}

// readAs writes data as one file and reads it as the scan does.
func readAs(t *testing.T, name string, data []byte) (model.Track, string) {
	t.Helper()
	folders := testkit.Folders(t)
	file := filepath.Join(folders[model.RootLibrary], "Fog", name)
	if err := errors.Join(os.Mkdir(filepath.Dir(file), 0o755), os.WriteFile(file, data, 0o644)); err != nil {
		t.Fatal(err)
	}
	found, err := scan.Here(folders, model.Place{Root: model.RootLibrary, Rel: "Fog"})
	if err != nil || len(found.Tracks) != 1 {
		t.Fatalf("%s: %v", name, err)
	}
	return found.Tracks[0], file
}

// An MP3 in a RIFF frame is rightly called ".mp3": it is read as before.
func TestReadRIFFMP3(t *testing.T) {
	mp3 := sample(t, ".mp3")
	frames := mp3[model.ID3Size(mp3):]
	v1 := append([]byte("TAGOld"), make([]byte, 122)...)
	for name, data := range map[string][]byte{
		"layer III":    riffed(0x55, frames),
		"MPEG":         riffed(0x50, frames),
		"behind ID3v2": append(titled(), riffed(0x55, frames)...),
		"ID3v1 at end": append(riffed(0x55, frames), v1...),
	} {
		track, file := readAs(t, "1.mp3", data)
		tags, err := taglib.ReadTags(file)
		if err != nil {
			t.Fatal(err)
		}
		props, err := taglib.ReadProperties(file)
		if err != nil {
			t.Fatal(err)
		}
		if track.Actual != model.FormatUnknown || track.Length != props.Length || !maps.EqualFunc(track.Tags, model.Tags(tags), slices.Equal) {
			t.Errorf("%s: %q %v %v, TagLib by its name %v %v", name, track.Actual, track.Length, track.Tags, props.Length, tags)
		}
	}
}

// id3v1 is an ID3v1 tag as it ends a file.
func id3v1() []byte {
	tag := make([]byte, 128)
	copy(tag, "TAGOld")
	copy(tag[33:], "Ann")
	copy(tag[63:], "Fog")
	return tag
}

// plainSample is a sample whose own tags hold nothing but the program that
// wrote it, as ffmpeg leaves them.
func plainSample(t *testing.T, ext string) []byte {
	t.Helper()
	file := filepath.Join(t.TempDir(), "x"+ext)
	testkit.Audio(t, file, model.Tags{"ENCODER": {"Lavf"}})
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// A wrongly named file is never read worse than by its name: what TagLib finds
// there stays, be it from an ID3 tag in front or at the end.
func TestReadBehindID3(t *testing.T) {
	samples := map[string][]byte{".aac": adts(200)}
	for _, ext := range []string{".flac", ".m4a", ".ogg", ".opus", ".wav", ".aiff", ".wma"} {
		samples[ext] = plainSample(t, ext)
	}
	for ext, data := range samples {
		for how, tagged := range map[string][]byte{
			"ID3v2 in front": append(titled(), data...),
			"ID3v1 at end":   append(append([]byte{}, data...), id3v1()...),
		} {
			track, file := readAs(t, "1.mp3", tagged)
			old, err := taglib.ReadTags(file)
			if err != nil {
				old = nil
			}
			for field := range old {
				if _, ok := track.Tags[field]; !ok {
					t.Errorf("%s, %s: %s is lost (%q %q)", ext, how, field, track.Actual, track.Problem)
				}
			}
			if track.Problem != "" || track.Actual == model.FormatUnknown {
				t.Errorf("%s, %s: %q %q", ext, how, track.Actual, track.Problem)
			}
			folders := files.Folders{model.RootLibrary: filepath.Dir(file)}
			damaged, err := scan.Damaged(t.Context(), folders, model.Place{Root: model.RootLibrary, Rel: "."})
			if err != nil || len(damaged) > 0 {
				t.Errorf("%s, %s: damaged %v %v", ext, how, damaged, err)
			}
		}
	}
	// WavPack too: TagLib finds no length behind the tag.
	if track, _ := readAs(t, "1.mp3", append(titled(), "wvpk\x0c\x02\x00\x00"...)); track.Ending() != ".mp3" {
		t.Errorf("wavpack: %q", track.Ending())
	}
	// Where nothing is lost, the ending is corrected.
	for ext, data := range map[string][]byte{".flac": sample(t, ".flac"), ".ogg": sample(t, ".ogg"), ".opus": sample(t, ".opus")} {
		if track, _ := readAs(t, "1.mp3", append(titled(), data...)); track.Ending() != ext {
			t.Errorf("%s: %q %q", ext, track.Actual, track.Ending())
		}
	}
}

// A file of nothing but tags is not read to its end.
func TestFormatManyID3(t *testing.T) {
	for tags, want := range map[int]model.FileFormat{4: model.FormatFLAC, 5: model.FormatUnknown} {
		file := filepath.Join(t.TempDir(), "x.bin")
		data := append(bytes.Repeat(id3(10), tags), sample(t, ".flac")...)
		if err := os.WriteFile(file, data, 0o644); err != nil {
			t.Fatal(err)
		}
		if got, err := scan.Format(file); got != want || err != nil {
			t.Errorf("%d tags: %q %v, want %q", tags, got, err, want)
		}
	}
}

// covered is an ID3v2.4 tag that holds nothing but a front cover.
func covered(t *testing.T) []byte {
	body := append([]byte("\x00image/jpeg\x00\x03\x00"), testkit.Cover(t)...)
	frame := append([]byte{'A', 'P', 'I', 'C', 0, 0, byte(len(body) >> 7), byte(len(body) & 0x7f), 0, 0}, body...)
	head := []byte{'I', 'D', '3', 4, 0, 0, 0, 0, byte(len(frame) >> 7), byte(len(frame) & 0x7f)}
	return append(head, frame...)
}

// A cover only the reader of the old name finds keeps the file its name.
func TestReadBehindCover(t *testing.T) {
	for _, ext := range []string{".flac", ".ogg", ".opus"} {
		track, _ := readAs(t, "1.mp3", append(covered(t), sample(t, ext)...))
		if track.Pictures != 1 || track.Ending() != ".mp3" {
			t.Errorf("%s: %d pictures, %q %q", ext, track.Pictures, track.Actual, track.Ending())
		}
	}
}

// A cut MP4 behind an ID3 tag is told, a whole one is not.
func TestDamageBehindID3(t *testing.T) {
	m4a := sample(t, ".m4a")
	for want, data := range map[model.Damage][]byte{
		model.Whole: append(titled(), m4a...),
		model.Cut:   append(titled(), m4a[:len(m4a)*2/3]...),
	} {
		_, file := readAs(t, "1.mp3", data)
		folders := files.Folders{model.RootLibrary: filepath.Dir(file)}
		got, _, err := scan.Check(folders, model.Place{Root: model.RootLibrary, Rel: "1.mp3"})
		if got != want || err != nil {
			t.Errorf("%q %v, want %q", got, err, want)
		}
	}
}
