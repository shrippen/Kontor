package web

import (
	"strings"
	"testing"

	"kontor/internal/i18n"
)

// A cause of the system says more than what it broke: it comes before every
// wrapper.
func TestPlainCause(t *testing.T) {
	const full, denied, rofs, disk, slow = "Der Speicherplatz ist voll", "keine Rechte", "nur lesbar", "Lesefehler", "zu lange gedauert"
	causes := map[string]string{
		"no space left on device": full, "No space left on device": full, "disk quota exceeded": full,
		"database or disk is full (13)": full,
		"permission denied":             denied, "Permission denied": denied, "operation not permitted": denied,
		"read-only file system": rofs, "Read-only file system": rofs,
		"input/output error": disk, "Input/output error": disk, "disk I/O error (10)": disk,
		"context deadline exceeded": slow, "Connection timed out": slow,
		"i/o timeout": "erreicht den Dienst nicht",
	}
	wrappers := []string{
		"ffmpeg failed", "ffmpeg cannot decode the file", "ffmpeg could not decode it", "ffmpeg was stopped",
		"ffmpeg is missing",
		"c.m4b: exit status 1: [out#0] Error writing trailer",
		"too little room: how much is free for work is not known",
		"the file cannot be read", "the file is damaged", "the inbox cannot be read", "the answer could not be kept",
		"the request failed", "the library cannot be written just now", "moving to another file system needs rsync",
		"writing the tags damaged the sound (disk full?)", "the answer of MusicBrainz cannot be read",
		"files changed since", "the target folder exists already", "the copy differs from the source",
		"the chapters taken do not fit the files", "choose a picture first",
	}
	for _, wrapper := range wrappers {
		for cause, want := range causes {
			err := wrapper + ": /a/b.m4b: " + cause
			if got := plainText(i18n.German, err).Said; !strings.Contains(got, want) {
				t.Errorf("%q\n\t got %q\n\twant %q", err, got, want)
			}
		}
	}

	for _, w := range causeWordings {
		hit := false
		for cause := range causes {
			hit = hit || w.words.MatchString(cause)
		}
		if !hit {
			t.Errorf("no case for %s", w.words)
		}
	}
}

// A folder or title that is called like a cause does not choose the sentence.
func TestPlainCauseName(t *testing.T) {
	for err, want := range map[string]string{
		"this release is in the library already: Permission Denied/Live (2001)": "schon in der Bibliothek",
		"the library has this folder already: Permission Denied/Live":           "anderes Album",
		"the library has this folder already: Read-Only File System 2/Live":     "anderes Album",
		"cannot plan: two files for \"Bo: Permission Denied.flac\"":             "Permission Denied.flac",
	} {
		if got := plainText(i18n.German, err).Said; !strings.Contains(got, want) {
			t.Errorf("%q\n\t got %q\n\twant %q", err, got, want)
		}
	}
}

// Room that is not known is not room that is lacking.
func TestPlainRoomUnknown(t *testing.T) {
	err := "too little room: how much is free for work is not known: stat /w: no such file or directory"
	if got := plainText(i18n.German, err).Said; !strings.Contains(got, "fehlt") {
		t.Errorf("got %q", got)
	}
}

// A wrong field of an entry is named, with what it takes.
func TestPlainEntry(t *testing.T) {
	for err, want := range map[string]string{
		`not possible in an entry: barcode "123", need 8 to 14 digits or "none"`:  "Barcode „123“ geht nicht: 8 bis 14 Ziffern, oder „none“.",
		`not possible in an entry: date "1.2.", need 2026, 2026-12 or 2026-12-23`: "Datum „1.2.“ geht nicht: 2026, 2026-12 oder 2026-12-23.",
		`not possible in an entry: country "Deu", need two letters`:               "Land „Deu“ geht nicht: zwei Buchstaben, z. B. DE.",
		`not possible in an entry: not from the bookmarklet`:                      "Lesezeichen",
		`not possible in an entry: "x" is no album of VGMdb`:                      "kein Album von VGMdb",
		`not possible in an entry: no title found on the page`:                    "kein Titel",
	} {
		if got := plainText(i18n.German, err).Said; !strings.Contains(got, want) {
			t.Errorf("%q\n\t got %q\n\twant %q", err, got, want)
		}
	}
}
