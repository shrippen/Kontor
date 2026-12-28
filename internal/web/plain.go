package web

import (
	"path"
	"regexp"
	"strings"
	"time"

	"kontor/internal/i18n"
)

// Errors are stored as their words (the problem of a folder, the note of a
// change). Here they are told by those words and said in the owner's language;
// plain_test makes each from the error itself.
//
//	"preview: number of tracks differs: folder 31, release 11"
//	  -> "Der Ordner hat 31 Titel, diese Ausgabe 11. …", the words folded

// problemText is such an error as a page shows it (template "problem").
type problemText struct {
	Lead     string // key of the text before the sentence, or ""
	Said     string
	Original string // the words as stored, or "" if Said holds all
}

// wording is the words of an error and the key of its sentence. The groups of
// words fill the sentence in their order: "file" by its name alone, "span" as
// a length, "tag" by its label.
type wording struct {
	key   string
	words *regexp.Regexp
}

func says(key, words string) wording { return wording{key, regexp.MustCompile(words)} }

const unknownProblem = "problem.unknown"

// wordings are tried in turn: an error that wraps another comes before it.
var wordings = []wording{
	says("problem.unlike", `the tracks of the album in the library cannot be told apart`),
	says("problem.count", `number of tracks differs: folder (\d+), release (\d+)`),
	says("problem.count", `which file is which track: (\d+) files, (\d+) tracks`),
	says("problem.lacking", `tracks lack: (\d+) of (\d+)`),
	says("problem.lasts", `which file is which track: (?P<file>.+) lasts (?P<span>\S+), track (\d+) of the release (?P<span2>\S+)`),
	says("problem.called", `which file is which track: (?P<file>.+) is called "(.*)" like track (\d+) of the release, not track (\d+)`),
	says("problem.numbered", `which file is which track: (?P<file>.+) has (?P<tag>[A-Z]+) (\d+), the release (\d+)`),
	says("problem.unsettled", `nothing settles (?P<file>.+): neither its number`),
	says("problem.empty", `no audio files`),
	says("problem.books", `this folder of the inbox is for audiobooks`),
	says("problem.nonames", `the tags name no album or no artist`),

	says("problem.mb.busy", `MusicBrainz is busy`),
	says("problem.mb.unknown", `MusicBrainz does not know this release`),
	says("problem.mb.refused", `MusicBrainz refuses the request`),
	says("problem.mb.id", `not a MusicBrainz ID`),
	says("problem.mb.answer", `the answer of MusicBrainz cannot be read`),

	says("problem.otherrelease", `the album in the library is not of this release`),
	says("problem.nonumbers", `the album in the library has tracks without a number`),
	says("problem.nothinglacks", `nothing to add: the album in the library has these tracks`),
	says("problem.elsewhere", `the new tracks would not go into the album's folder`),
	says("problem.nothere", `the library holds no album this folder could replace`),
	says("problem.nested", `the album to replace has another album in a subfolder`),
	says("problem.inside", `the new album would lie inside or around the one it replaces`),
	says("problem.there", `this release is in the library already: (.+)`),
	says("problem.named", `an album of this name is in the library already: (.+)`),
	says("problem.pairing", `the files or the release changed since you assigned them`),
	says("problem.noshelve", `this folder cannot be moved or deleted now`),
	says("problem.nosplit", `fewer than two albums to split`),
	says("problem.moved", `the folder changed since it was searched`),
	says("problem.bookchanged", `the folder changed since it was read`),

	says("problem.nooriginal", `the original is no longer in the trash`),
	says("problem.blocked", `another file is where the original would go back`),
	says("problem.changed", `files changed since`),
	says("problem.taken", `the library has this folder already: (.+)`),
	says("problem.occupied", `the target folder exists already`),
	says("problem.imported", `this album was imported already`),
	says("problem.outdated", `this preview was made before an import`),
	says("problem.superseded", `a newer preview took the place`),
	says("problem.state", `not possible in this state`),
	says("problem.library", `this is not the library Kontor knows`),
	says("problem.newlibrary", `the library is empty; if that is right`),
	says("problem.unfinished", `an earlier change of this album comes first`),
	says("problem.copy", `the copy differs from the (?:original|source)`),
	says("problem.notrash", `the folder of the trash is missing`),
	says("problem.used", `an earlier album had this folder name`),
	says("problem.reassigned", `the files were assigned anew since the preview`),
	says("problem.kept", `a field was protected since the preview`),
	says("problem.restored", `was at work when the copy of kontor\.db was made`),

	says("problem.readonly", `read-only mode: no music file is changed`),
	says("problem.exists", `target exists`),
	says("problem.link", `a link cannot go to the trash`),
	says("problem.verify", `tags read back differ from the tags written`),
	says("problem.people", `a role in the list of people would be lost`),
	says("problem.odd", `has a tag that writing would change`),
	says("problem.busy", `another run of Kontor writes now`),
	says("problem.folder", `music folder is not there`),
	says("problem.ending", `the extension does not fit the content`),

	says("problem.notags", `tags give no path`),
	says("problem.rule", `path rule`),
	says("problem.twofiles", `cannot plan: two files for "(?P<file>.+)"`),
	says("problem.same", `the tags are like that already`),

	says("problem.full", `no space left on device|disk quota exceeded`),
	says("problem.denied", `permission denied|operation not permitted`),
	says("problem.rofs", `read-only file system`),
	says("problem.io", `input/output error`),
	says("problem.network", `dial tcp|no such host|connection refused|connection reset|i/o timeout|deadline exceeded|Client\.Timeout|unexpected EOF|TLS handshake`),
	says("problem.gone", `no such file or directory`),
}

// wordingOf is the key of the sentence for text and what fills it, "" if the
// words are not known.
func wordingOf(text string) (string, []string) {
	for _, w := range wordings {
		if found := w.words.FindStringSubmatch(text); found != nil {
			return w.key, found
		}
	}
	return "", nil
}

// plainText says a stored error.
func plainText(lang i18n.Lang, text string) problemText {
	for _, w := range wordings {
		found := w.words.FindStringSubmatch(text)
		if found == nil {
			continue
		}
		args := make([]any, len(found)-1)
		for i, name := range w.words.SubexpNames()[1:] {
			args[i] = filling(lang, name, found[i+1])
		}
		return problemText{Said: i18n.T(lang, w.key, args...), Original: text}
	}
	return problemText{Said: i18n.T(lang, unknownProblem), Original: text}
}

// plainErr is plainText for an error at hand; what editError knows of an edit
// comes first and says all.
func plainErr(lang i18n.Lang, err error) problemText {
	if said := editError(lang, err); said != err.Error() {
		return problemText{Said: said}
	}
	return plainText(lang, err.Error())
}

// filling is one group of the words as the sentence shows it.
func filling(lang i18n.Lang, group, value string) string {
	switch {
	case group == "file": // "inbox:preview/Fog/01.flac" -> "01.flac"
		return path.Base(value[strings.Index(value, ":")+1:])
	case strings.HasPrefix(group, "span"):
		if d, err := time.ParseDuration(value); err == nil {
			return clock(d)
		}
	case group == "tag":
		return tagLabel(lang, value)
	}
	return value
}

// led puts a lead before a problem: "Kontor kann nichts einlagern:".
func led(key string, p problemText) problemText {
	p.Lead = key
	return p
}

// noteSaid is the note of a change as a part of another text. That has no room
// to fold, so words that are not known stay as they are.
type noteSaid string

func (n noteSaid) in(lang i18n.Lang) string {
	if key, _ := wordingOf(string(n)); key == "" {
		return string(n)
	}
	return plainText(lang, string(n)).Said
}
