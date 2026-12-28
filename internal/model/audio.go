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
