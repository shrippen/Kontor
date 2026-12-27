package model

import (
	"bytes"
	"encoding/binary"
	"path"
	"slices"
	"strings"
)

// FileFormat is what a file is by its first bytes, whatever it is named (#288).
type FileFormat string

const (
	FormatUnknown FileFormat = "" // not told, which is never "wrong"
	FormatFLAC    FileFormat = "flac"
	FormatMP3     FileFormat = "mp3"
	FormatVorbis  FileFormat = "vorbis"  // in Ogg
	FormatOpus    FileFormat = "opus"    // in Ogg
	FormatOggFLAC FileFormat = "oggflac" // FLAC in Ogg
	FormatMP4     FileFormat = "mp4"
	FormatWAV     FileFormat = "wav"
	FormatAIFF    FileFormat = "aiff"
	FormatWMA     FileFormat = "wma"
	FormatAPE     FileFormat = "ape"
	FormatWavPack FileFormat = "wavpack"
	FormatMPC     FileFormat = "mpc"
	FormatDSF     FileFormat = "dsf"
	FormatAAC     FileFormat = "aac" // ADTS
)

// hidden marks a format whose ending a file cannot have without losing what
// TagLib reads by its name, e.g. behind an ID3 tag: it is told, and keeps it.
const hidden = "+hidden"

// Hide is the format of such a file.
func (f FileFormat) Hide() FileFormat { return f + hidden }

// Hidden says whether the file keeps its ending for that.
func (f FileFormat) Hidden() bool { return strings.HasSuffix(string(f), hidden) }

func (f FileFormat) plain() FileFormat { return FileFormat(strings.TrimSuffix(string(f), hidden)) }

// endings are the extensions a format may have; the first is the one a
// wrongly named file gets.
var endings = map[FileFormat][]string{
	FormatFLAC: {".flac"},
	FormatMP3:  {".mp3"},
	// ".opus" in ".ogg" is allowed, Vorbis in ".opus" is not.
	FormatVorbis:  {".ogg", ".oga"},
	FormatOpus:    {".opus", ".ogg", ".oga"},
	FormatOggFLAC: {".ogg", ".oga"},
	FormatMP4:     {".m4a", ".m4b", ".mp4", ".alac"},
	FormatWAV:     {".wav"},
	FormatAIFF:    {".aiff", ".aif"},
	FormatWMA:     {".wma"},
	FormatAPE:     {".ape"},
	FormatWavPack: {".wv"},
	FormatMPC:     {".mpc"},
	FormatDSF:     {".dsf"},
	FormatAAC:     {".aac"},
}

// labels are how formats are named to the owner, the same in every language.
var labels = map[FileFormat]string{
	FormatFLAC: "FLAC", FormatMP3: "MP3", FormatVorbis: "Ogg Vorbis", FormatOpus: "Ogg Opus", FormatOggFLAC: "Ogg FLAC",
	FormatMP4: "MP4", FormatWAV: "WAV", FormatAIFF: "AIFF", FormatWMA: "WMA", FormatAPE: "APE", FormatWavPack: "WavPack",
	FormatMPC: "Musepack", FormatDSF: "DSF", FormatAAC: "AAC",
}

// Label names the format.
func (f FileFormat) Label() string { return labels[f.plain()] }

// Fits says whether a file of this format may have this name.
func (f FileFormat) Fits(name string) bool {
	return f == FormatUnknown || slices.Contains(endings[f.plain()], strings.ToLower(path.Ext(name)))
}

// Ext is the extension a file of this format should have, "" if unknown.
func (f FileFormat) Ext() string {
	if f == FormatUnknown {
		return ""
	}
	return endings[f.plain()][0]
}

// Renamable says whether Kontor still reads the file once it has the ending
// of its content: it does not take ".dsf" for music, and a hidden one would be
// read worse.
func (f FileFormat) Renamable() bool { return f != FormatUnknown && f != FormatDSF && !f.Hidden() }

// Rename is the name with the ending of the format: "01.mp3" gives "01.flac".
func (f FileFormat) Rename(name string) string {
	return strings.TrimSuffix(name, path.Ext(name)) + f.Ext()
}

// SniffLen is how many bytes Sniff wants to see.
const SniffLen = 4096

const (
	id3Head   = 10
	id3Footer = 0x10
)

// ID3Size is the length of the ID3v2 tag the bytes begin with, 0 for none.
// Any format may follow it.
func ID3Size(head []byte) int64 {
	if len(head) < id3Head || string(head[:3]) != "ID3" {
		return 0
	}
	size := int64(head[6]&0x7f)<<21 | int64(head[7]&0x7f)<<14 | int64(head[8]&0x7f)<<7 | int64(head[9]&0x7f)
	if head[5]&id3Footer != 0 {
		size += id3Head
	}
	return id3Head + size
}

// asfHeader starts a WMA file.
const asfHeader = "\x30\x26\xb2\x75\x8e\x66\xcf\x11\xa6\xd9\x00\xaa\x00\x62\xce\x6c"

// magics are the formats told by what they begin with.
var magics = []struct {
	magic  string
	format FileFormat
}{
	{"fLaC", FormatFLAC},
	{asfHeader, FormatWMA},
	{"MAC ", FormatAPE},
	{"wvpk", FormatWavPack},
	{"MPCK", FormatMPC},
	{"MP+", FormatMPC},
	{"DSD ", FormatDSF},
}

// Sniff tells the format by the first bytes behind any ID3 tag. It is careful:
// what it does not know is FormatUnknown.
func Sniff(head []byte) FileFormat {
	for _, m := range magics {
		if bytes.HasPrefix(head, []byte(m.magic)) {
			return m.format
		}
	}
	switch {
	case bytes.HasPrefix(head, []byte("OggS")):
		return sniffOgg(head)
	case at(head, 4, "ftyp") || bareMP4(head):
		return FormatMP4
	case (at(head, 0, "RIFF") || at(head, 0, "RF64")) && at(head, 8, "WAVE"):
		return sniffWave(head)
	case at(head, 0, "FORM") && (at(head, 8, "AIFF") || at(head, 8, "AIFC")):
		return FormatAIFF
	case frames(head, mp3Frame):
		return FormatMP3
	case frames(head, adtsFrame):
		return FormatAAC
	}
	return FormatUnknown
}

func at(head []byte, pos int, magic string) bool {
	return len(head) >= pos+len(magic) && string(head[pos:pos+len(magic)]) == magic
}

// mp4Tops are the boxes an MP4 file may begin with.
var mp4Tops = []string{"ftyp", "moov", "mdat", "free", "wide", "skip"}

// MP4Top says whether an MP4 file may begin with a box of this name.
func MP4Top(name string) bool { return slices.Contains(mp4Tops, name) }

// bareMP4 says whether the bytes begin an MP4 without "ftyp", as old QuickTime
// wrote it. The names of its boxes are words, so each asks for more.
//
//	size "moov" size "mvhd" | 8 "wide" size "mdat" | n "free" … size "mdat"
func bareMP4(head []byte) bool {
	const boxHead, longSize = 8, 1
	const textSize = 1 << 29 // letters in front of a name read as this or more
	if len(head) < boxHead {
		return false
	}
	size := binary.BigEndian.Uint32(head)
	if size >= textSize {
		return false
	}

	switch string(head[4:boxHead]) {
	case "mdat":
		return size == longSize || size > boxHead
	case "moov":
		return size > boxHead && at(head, boxHead+4, "mvhd")
	case "wide":
		return size == boxHead && at(head, boxHead+4, "mdat")
	case "free", "skip":
		next := int(size)
		return next >= boxHead && len(head) >= next+boxHead && MP4Top(string(head[next+4:next+boxHead]))
	}
	return false
}

// sniffWave looks for the kind of sound in the "fmt " chunk. MPEG in a RIFF
// frame is rightly called ".mp3", so it is not told.
//
//	"RIFF" size "WAVE" [ id size data ]...
func sniffWave(head []byte) FileFormat {
	const (
		first, chunkHead = 12, 8
		mpeg, layer3     = 0x50, 0x55
	)
	for pos := int64(first); pos+chunkHead+2 <= int64(len(head)); {
		size := int64(binary.LittleEndian.Uint32(head[pos+4:]))
		if string(head[pos:pos+4]) != "fmt " {
			pos += chunkHead + size + size&1 // chunks start at even places
			continue
		}
		if tag := binary.LittleEndian.Uint16(head[pos+chunkHead:]); tag == mpeg || tag == layer3 {
			return FormatUnknown
		}
		return FormatWAV
	}
	return FormatUnknown
}

// sniffOgg looks at the first packet of the first page.
func sniffOgg(head []byte) FileFormat {
	const pageHead, segmentsAt = 27, 26
	if len(head) < pageHead {
		return FormatUnknown
	}
	packet := pageHead + int(head[segmentsAt])
	switch {
	case at(head, packet, "\x01vorbis"):
		return FormatVorbis
	case at(head, packet, "OpusHead"):
		return FormatOpus
	case at(head, packet, "\x7fFLAC"):
		return FormatOggFLAC
	}
	return FormatUnknown
}

// frame gives the length of the audio frame at the start of b and what all
// frames of a stream have in common; 0 if there is none.
type frame func(b []byte) (length int, kind uint32)

// frames says whether two frames of one stream follow each other at the start:
// a single sync word turns up by chance.
func frames(head []byte, read frame) bool {
	first, kind := read(head)
	if first == 0 || first >= len(head) {
		return false
	}
	next, same := read(head[first:])
	return next > 0 && same == kind
}

// bitrates of MPEG layer III in kbit/s, by their index.
var (
	mpeg1Rates = []int{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 0}
	mpeg2Rates = []int{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160, 0}
	// sampleRates of MPEG 1; MPEG 2 has half, MPEG 2.5 a quarter.
	sampleRates = []int{44100, 48000, 32000, 0}
)

// mp3Frame reads a header of MPEG layer III.
func mp3Frame(b []byte) (int, uint32) {
	const (
		sync         = 0xffe00000
		kindMask     = 0xfffe0c00 // sync, version, layer, sample rate
		layer3       = 1
		reserved     = 1
		mpeg1, mpeg2 = 3, 2
	)
	if len(b) < 4 {
		return 0, 0
	}
	h := binary.BigEndian.Uint32(b)
	version, layer := h>>19&3, h>>17&3
	if h&sync != sync || version == reserved || layer != layer3 {
		return 0, 0
	}

	rates, samples, divide := mpeg1Rates, 144, 1
	if version != mpeg1 {
		rates, samples, divide = mpeg2Rates, 72, 4
	}
	if version == mpeg2 {
		divide = 2
	}
	rate, sample := rates[h>>12&15]*1000, sampleRates[h>>10&3]/divide
	if rate == 0 || sample == 0 {
		return 0, 0
	}
	return samples*rate/sample + int(h>>9&1), h & kindMask
}

// adtsFrame reads a header of AAC in ADTS.
func adtsFrame(b []byte) (int, uint32) {
	const (
		headLen   = 7
		sync      = 0xfff0 // 12 bits, with layer 0 behind the version bit
		syncMask  = 0xfff6
		rateCount = 13
	)
	if len(b) < headLen || binary.BigEndian.Uint16(b)&syncMask != sync || b[2]>>2&15 >= rateCount {
		return 0, 0
	}
	length := int(b[3]&3)<<11 | int(b[4])<<3 | int(b[5])>>5
	if length < headLen {
		return 0, 0
	}
	// ID, profile, sample rate and channels.
	return length, binary.BigEndian.Uint32(b) & 0xfffffdc0
}

// Ending is the extension the track should have.
func (t Track) Ending() string {
	if t.Actual.Renamable() {
		return t.Actual.Ext()
	}
	return path.Ext(t.Place.Rel)
}

// Named is the path of the track with that extension.
func (t Track) Named() string {
	return strings.TrimSuffix(t.Place.Rel, path.Ext(t.Place.Rel)) + t.Ending()
}
