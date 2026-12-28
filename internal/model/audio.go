package model

import (
	"path"
	"strings"
)

var audioExts = map[string]bool{
	".aac": true, ".aif": true, ".aiff": true, ".alac": true, ".ape": true, ".flac": true,
	".m4a": true, ".m4b": true, ".mp3": true, ".mpc": true, ".ogg": true, ".opus": true, ".wav": true,
	".wma": true, ".wv": true,
}

// IsAudio tells by the extension whether a file carries tags.
func IsAudio(name string) bool { return audioExts[strings.ToLower(path.Ext(name))] }

// appleDouble starts the file macOS puts beside another, with that one's name
// behind it.
const appleDouble = "._"

// AppleDouble says whether a file is one of these: "._01.flac" holds no sound.
// Other names with a dot in front are the owner's: "...One.flac".
func AppleDouble(name string) bool { return strings.HasPrefix(path.Base(name), appleDouble) }
