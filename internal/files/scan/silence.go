package scan

import (
	"bytes"
	"errors"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"kontor/internal/files"
	"kontor/internal/model"
)

// padders are the encoders whose word on the silence ffmpeg trusts.
var padders = []string{"LAME", "Lavf", "Lavc"}

// Silence is what the encoder of an mp3 added before and behind the sound. The
// length of the track counts it, though ffmpeg leaves it out. It is 0 where
// the file does not name it: ffmpeg then takes it for sound.
func Silence(folders files.Folders, track model.Track) (time.Duration, error) {
	if strings.ToLower(filepath.Ext(track.Place.Rel)) != ".mp3" || track.Audio.SampleRate <= 0 {
		return 0, nil
	}
	abs, err := folders.Abs(track.Place)
	if err != nil {
		return 0, err
	}
	file, err := files.Open(abs)
	if err != nil {
		return 0, err
	}
	defer file.Close()
	start, err := afterID3(file)
	if err != nil {
		return 0, err
	}

	data := make([]byte, 2*startSlack)
	n, err := file.ReadAt(data, start)
	if err != nil && !errors.Is(err, io.EOF) {
		return 0, err
	}
	at := firstFrame(data[:n], 0, min(n, startSlack))
	if at < 0 {
		return 0, nil
	}
	silence := time.Duration(padding(data[at:n])) * time.Second / time.Duration(track.Audio.SampleRate)
	return silence.Round(time.Millisecond), nil // as TagLib gives lengths
}

// padding is the number of samples of silence the first frame names:
//
//	"Info" flags [frames] [bytes] [table] [quality] "LAME3.100" ... 12 bits before, 12 bits behind
//
// What is in brackets is there if its flag says so.
func padding(data []byte) int {
	data = data[:min(mp3Frame(data), len(data))]
	at := max(bytes.Index(data[:min(len(data), 48)], []byte("Xing")), bytes.Index(data[:min(len(data), 48)], []byte("Info")))
	if at < 0 || len(data) < at+8 {
		return 0
	}
	flags := data[at+7]
	at += 8
	for bit, size := range []int{4, 4, 100, 4} {
		if flags>>bit&1 == 1 {
			at += size
		}
	}

	const before = 21 // bytes from the name of the encoder on
	if len(data) < at+before+3 || !slices.Contains(padders, string(data[at:at+4])) {
		return 0
	}
	both := data[at+before:]
	return int(both[0])<<4 + int(both[1]>>4) + int(both[1]&15)<<8 + int(both[2])
}
