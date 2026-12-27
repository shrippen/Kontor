package settings

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMusicBrainz(t *testing.T) {
	folders := "inbox: /a/in\nlibrary: /a/lib\ntrash: /a/trash\n"
	load := func(block string) (Settings, error) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, FileName), []byte(folders+block), 0o600); err != nil {
			t.Fatal(err)
		}
		return Load(dir)
	}

	// What is taken, and what it becomes.
	for block, want := range map[string]MusicBrainz{
		"":                               defaultMusicBrainz(),
		"musicbrainz:\n":                 defaultMusicBrainz(),
		"musicbrainz: { per_second: 1 }": defaultMusicBrainz(),
		"musicbrainz: { url: 'http://mirror.lan:5000/ws/2', per_second: 50 }": {URL: "http://mirror.lan:5000/ws/2/", PerSecond: 50},
		"musicbrainz: { url: 'https://notmusicbrainz.org/', per_second: 5 }":  {URL: "https://notmusicbrainz.org/", PerSecond: 5},
		"musicbrainz: { url: 'https://musicbrainz.org.lan', per_second: 5 }":  {URL: "https://musicbrainz.org.lan/", PerSecond: 5},
		"musicbrainz: { url: 'https://beta.musicbrainz.org/ws/2/' }":          {URL: "https://beta.musicbrainz.org/ws/2/", PerSecond: 1},
	} {
		set, err := load(block)
		if err != nil || set.MusicBrainz != want {
			t.Errorf("%q: %+v, %v; want %+v", block, set.MusicBrainz, err, want)
		}
	}

	// What is refused: the block, and a part of the error.
	for block, want := range map[string]string{
		"url: 'ftp://mirror.lan/'":                                 "url:",
		"url: 'mirror.lan/ws/2/'":                                  "url:",
		"url: ''":                                                  "url:",
		"url: 'http://:5000/'":                                     "url:",
		"url: 'http://u:secret@mirror.lan/'":                       "url:",
		"url: 'http://mirror.lan/?a=b'":                            "url:",
		"url: 'http://mirror.lan/#a'":                              "url:",
		"url: 'http://ｍusicbrainz.org/', per_second: 2":            "url:",
		"per_second: 0":                                            "from 1 to 50",
		"url: 'http://mirror.lan/', per_second: 51":                "from 1 to 50",
		"url: 'http://mirror.lan/', per_second: 1.5":               "whole number",
		"per_second: 2":                                            "musicbrainz.org allows 1",
		"url: 'https://MusicBrainz.ORG/', per_second: 2":           "musicbrainz.org allows 1",
		"url: 'https://beta.musicbrainz.org', per_second: 2":       "musicbrainz.org allows 1",
		"url: 'http://test.musicbrainz.org.:8080/', per_second: 2": "musicbrainz.org allows 1",
	} {
		_, err := load("musicbrainz: { " + block + " }")
		if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "secret") {
			t.Errorf("%q: %v; want %q", block, err, want)
		}
	}
}
