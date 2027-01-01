package web

import (
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"kontor/internal/i18n"
	"kontor/internal/model"
	"kontor/internal/services/inbox"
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
	unknown  bool   // Said only says that it did not work
}

// wording is the words of an error and the key of its sentence. The groups of
// words fill the sentence in their order: "file" by its name alone, "span" as
// a length, "tag" by its label, "cmd" as it stands; what the error quotes
// loses the quotes.
type wording struct {
	key   string
	words *regexp.Regexp
}

// says is a wording. Its words count only at the start of the error or of what
// it wraps, so that the name of a file does not choose the sentence:
//
//	copy inbox:x/target exists.flac: write: no space left on device
//	                                        ^ here, not at "target exists"
func says(key, words string) wording {
	return wording{key, regexp.MustCompile(`(?:^|: )(?:` + words + `)`)}
}

// causes is says for words that a name may have too: nothing of a name may
// follow, as in "…: Permission Denied/Live".
func causes(key, words string) wording {
	return says(key, `(?:`+words+`)(?:$|[\n;,]|: | \()`)
}

const (
	unknownProblem = "problem.unknown"
	failedLead     = "problem.failed"

	quoted   = `"(?:[^"\\]|\\.)*"` // as %q writes a name
	ofLib    = `library (?P<name>` + quoted + `): `
	adoptCmd = `kontor adopt (?P<cmd>` + quoted + `)`
	unknowns = `this is not the library Kontor knows; is it mounted\? If `
)

// wordings are tried in turn: an error that wraps another comes before it,
// but not before a cause of the system. Those of the pages come before the
// stored ones, as some say more of them ("path rule 2 …: unknown field x"
// before "path rule"); the general ones come last.
var wordings = slices.Concat(composedWordings, settingWordings, supplyWordings, causeWordings, pageWordings, storedWordings, restWordings)

// composedWordings say more than their cause, which comes with them.
var composedWordings = []wording{
	// The music holds up what the books do.
	says("problem.music.away", `no book is stored or taken back while the music is not there: (?P<cause>.+)`),
	says("problem.catalogue", `the change is done, but the folder cannot be read`),
	// takeback.go wraps the link into "files changed", which would not name it.
	says("problem.linkout.back", `files changed since: path outside the configured folders by a link`),
	// What a plugin says is its own, even if it sounds like an error of Kontor.
	says("problem.plugin.says", `the plugin reports: (?P<cmd>[^;\s](?s:.*?))(?:; stderr: (?s:.*))?$`),
	says("problem.plugin.setup", `plugin \S+: plugin\.yaml: `),
	says("problem.plugin.setup", `plugin \S+ \S+: exec: "`),
	says("problem.plugin.setup", `plugin \S+ \S+: (?s:.*?)kontor: sandbox: run \S+: no such file or directory`),
	says("problem.plugin.venv", `plugin \S+ \S+: (?s:.*?)kontor: sandbox: \S+ lies outside the plugin`),
}

// causeWordings are what the system says, also in the log of a program. They
// say more than what wraps them: "ffmpeg failed: …: No space left on device"
// is a full disk.
var causeWordings = []wording{
	causes("problem.full", `(?i:no space left on device|disk quota exceeded|database or disk is full)`),
	causes("problem.denied", `(?i:permission denied|operation not permitted)`),
	causes("problem.rofs", `(?i:read-only file system)`),
	causes("problem.io", `(?i:input/output error|disk I/O error)`),
	causes("problem.timeout", `(?i:(?:context )?deadline exceeded|connection timed out)`),
	causes("problem.network", `i/o timeout`),
}

// storedWordings are of the inbox, the history and the writer.
var storedWordings = []wording{
	says("problem.unlike", `the tracks of the album in the library cannot be told apart`),
	says("problem.count", `number of tracks differs: folder (\d+), release (\d+)`),
	says("problem.count", `cannot tell which file is which track: (\d+) files, (\d+) tracks`),
	says("problem.lacking", `tracks lack: (\d+) of (\d+)`),
	says("problem.lasts", `cannot tell which file is which track: (?P<file>.+) lasts (?P<span>\S+), track (\d+) of the release (?P<span2>\S+)`),
	says("problem.called", `cannot tell which file is which track: (?P<file>.+) is called (?P<title>`+quoted+`) like track (\d+) of the release, not track (\d+)`),
	says("problem.numbered", `cannot tell which file is which track: (?P<file>.+) has (?P<tag>[A-Z]+) (\d+), the release (\d+)`),
	says("problem.unsettled", `nothing settles (?P<file>.+): neither its number`),
	says("problem.empty", `no audio files`),
	says("problem.tags.large", `(?:the )?tags (?:are )?too large`),
	says("problem.books", `this folder of the inbox is for audiobooks`),
	says("problem.nonames", `the tags name no album or no artist`),

	says("problem.audible.busy", `audible series: too many requests`),
	says("problem.audible.answer", `audible series: unexpected answer`),
	says("problem.audible.unknown", `audible series: no such series`),
	says("problem.audible.refused", `audible series: status (\d+)`),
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
	says("problem.other", ofLib+unknowns+`its folder .*`+adoptCmd),
	says("problem.unused", ofLib+unknowns+`this empty folder`),
	says("problem.adopt.empty", ofLib+`this library was not adopted under its name yet, and its folder is empty.*`+adoptCmd),
	says("problem.adopt", ofLib+`this library was not adopted under its name yet; .*`+adoptCmd),
	says("problem.library", `this is not the library Kontor knows`),
	says("problem.inbox", `this is not the inbox Kontor knows`),
	says("problem.newlibrary", `the library is empty; if that is right`),
	says("problem.unfinished", `an earlier change of this album comes first`),
	says("problem.copy", `the copy differs from the original`),
	says("problem.copy", `the copy differs from the source`),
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
	says("problem.odd", `this file has a tag that writing would change`),
	says("problem.busy", `another run of Kontor writes now`),
	says("problem.folder", `music folder is not there`),
	says("problem.ending", `the extension does not fit the content`),

	says("problem.notags", `tags give no path`),
	says("problem.rule", `path rule`),
	says("problem.twofiles", `cannot plan: two files for (?P<file>`+quoted+`)`),
	says("problem.same", `the tags are like that already`),

	says("problem.network", `dial tcp`),
	says("problem.network", `no such host`),
	says("problem.network", `connection refused`),
	says("problem.network", `connection reset`),
	says("problem.network", `net/http: request canceled`),
	says("problem.network", `unexpected EOF`),
	says("problem.network", `(?:net/http: )?TLS handshake`),
	says("problem.gone", `no such file or directory`),
}

// restWordings come after all others, so that the general ones ("cannot plan")
// take only what no closer one says.
var restWordings = []wording{
	says("problem.linkout", `path outside the configured folders by a link`),
	says("problem.internal", `path outside the configured folders`),
	says("problem.internal", `the content to write is not the one planned`),
	says("problem.internal", `the folder of joined books is only copied from`),
	says("problem.internal", `a file of backup only goes to the trash and back`),
	says("problem.internal", `the folder of artist pictures takes only pictures`),
	says("problem.internal", `unknown step `+quoted),

	says("problem.special", `a link, or neither a file nor a folder`),
	says("problem.special", `only a plain file can go to another file system`),
	causes("problem.special", `[^\n]+ is not an ordinary file`),
	says("problem.replaced", `the source changed during the move`),
	says("problem.writing", `written to during the check`),
	says("problem.writing", `the folder was written to`),
	says("problem.format", `cannot check the sound of this format`),
	says("problem.damaged", `file is cut short or broken`),
	says("problem.damaged", `this tag has a size of 64 bits`),
	says("problem.picture.unread", `no picture read from the track`),
	says("problem.gone", `it went while Kontor looked`),
	says("problem.timeout", `the drive does not answer`),
	says("problem.text.long", `the text is too long`),
	says("problem.text.encoding", `the encoding of the text is not clear`),

	says("problem.book.there", `the book lies in that folder already`),
	says("problem.book.half", `a file Kontor left half written lies with the book`),
	says("problem.twofolders", `cannot plan: one album, two folders`),
	says("problem.book.half", `cannot plan: `+quoted+` is a file Kontor left half written`),
	says("problem.plan", `cannot plan`),
	says("problem.nolibrary", `its library is not in kontor\.yaml`),
	says("problem.onefolder", `on this disk both names are the same folder`),
	says("problem.fetch.nomusic", `there is nothing to hand over`),
	says("problem.fetch.cut", `stopped before the files were in the inbox`),
	says("problem.release.notracks", `release has no audio tracks`),
	says("problem.secret", `a stored secret cannot be read`),

	says("problem.form.unreadable", `the form lacks a field`),
	says("problem.nopick", `no folder chosen`),
	says("problem.aliases", `the aliases in kontor\.yaml stand for too much`),
	says("problem.rules.comments", `the rules do not fit into kontor\.yaml: only comments differ`),
	says("problem.rules.section", `the rules do not fit into kontor\.yaml`),
	says("problem.rules.section", `more than one document`),
	says("problem.newer", `change \d+ is newer and should go back first`),
	says("problem.rules.artists", `artist_language`),

	// Outside services and programs. What the owner can act on comes first.
	says("problem.service.busy", `too many requests|audible search [^\n]*?: too many requests`),
	says("problem.discogs.refused", `discogs release \d+: token refused`),
	says("problem.discogs.unknown", `discogs release \d+: no such release`),
	says("problem.audnexus.unknown", `not in the Audible shop of this region`),
	says("problem.mb.query", `a search needs the album, and its artist`),
	says("problem.words", `a search needs author or title`),
	says("problem.cover.bad", `no picture that can be a cover`),
	says("problem.picture.gone", `no picture there`),
	says("problem.tool.missing", `(?P<cmd>fpcalc|keyfinder-cli) is missing`),
	says("problem.tool.stopped", `(?P<cmd>fpcalc|keyfinder-cli) was stopped`),
	says("problem.tool.failed", `(?P<cmd>fpcalc): `),
	says("problem.rsync", `rsync is missing`),
	says("problem.chapters", `the first chapter must start at 0|chapter \d+ does not start after|chapter at \S+: the book ends at`),
	says("problem.internal", `no files to join`),
	says("problem.m4b.wrong", `the m4b is wrong`),
	says("problem.plugin.slow", `(?:plugin [^\n]*?: )?took too long`),
	says("problem.plugin.version", `(?:plugin [^\n]*?: )?speaks another protocol version`),
	says("problem.plugin.odd", `the plugin left something that is no plain file`),
	says("problem.plugin", `a line is too long|ended without done|too many releases|done without a session|plugin [^\n]+?: `),

	// Any other answer, told by how its error begins.
	says("problem.service", `(?P<service>acoustid|listenbrainz): `),
	says("problem.service", `(?P<service>audible|audnexus|deezer|last\.fm|discogs|navidrome) [^\n]*?: `),
	says("problem.service.cover", `(?:amazon cover "|cover "|cover of release |pictures of release(?:-group)? )[^\n]*?: `),
	says("problem.service.answer", `answer too long|redirect refused`),
}

// wordingOf is the first wording text has and what fills its sentence, nil if
// the words are not known.
func wordingOf(text string) (*wording, []string) {
	for i := range wordings {
		if found := wordings[i].words.FindStringSubmatch(text); found != nil {
			return &wordings[i], found
		}
	}
	return nil, nil
}

// plainText says a stored error.
func plainText(lang i18n.Lang, text string) problemText {
	w, found := wordingOf(text)
	if w == nil {
		return problemText{Said: i18n.T(lang, unknownProblem), Original: text, unknown: true}
	}
	args := make([]any, len(found)-1)
	for i, name := range w.words.SubexpNames()[1:] {
		args[i] = filling(lang, name, found[i+1])
	}
	return problemText{Said: i18n.T(lang, w.key, args...), Original: text}
}

// retrySaid is the problem of a preview that is tried again: when, instead of
// what to do.
func retrySaid(lang i18n.Lang, next *inbox.Retry, problem string) problemText {
	said := i18n.T(lang, "inbox.retry", next.At.Format("15:04"), next.Try, next.Of)
	if next.Soon {
		said = i18n.T(lang, "inbox.retry.soon", next.Try, next.Of)
	}
	return problemText{Said: said, Original: problem}
}

// plainErr is plainText for an error at hand; what a page knows by the error
// itself (an edit, a picture, lyrics) comes first and says all.
func plainErr(lang i18n.Lang, err error) problemText {
	for _, told := range []func(i18n.Lang, error) string{pictureError, lyricsError} {
		if said := told(lang, err); said != err.Error() {
			return problemText{Said: said}
		}
	}
	return plainText(lang, err.Error())
}

// Known says whether the sentence tells more than that it did not work.
func (p problemText) Known() bool { return !p.unknown }

// told is an error for a script, which shows it behind "Hat nicht geklappt:"
// and has no room to fold: words that are not known stay as they are.
func told(lang i18n.Lang, err error) string {
	if err == nil {
		return ""
	}
	if p := plainErr(lang, err); p.Known() {
		return p.Said
	}
	return err.Error()
}

// serviceNames are the services by how their errors begin.
var serviceNames = map[string]string{
	"acoustid": "AcoustID", "audible": "Audible", "audnexus": "Audnexus", "deezer": "Deezer",
	"last.fm": "Last.fm", "listenbrainz": "ListenBrainz", "discogs": "Discogs", "navidrome": "Navidrome",
}

// filling is one group of the words as the sentence shows it.
func filling(lang i18n.Lang, group, value string) string {
	if group == "cmd" {
		return value
	}
	if plain, err := strconv.Unquote(value); err == nil {
		value = plain
	}

	switch {
	case group == "file": // "inbox:preview/Fog/01.flac" -> "01.flac"
		return path.Base(unrooted(value))
	case strings.HasPrefix(group, "span"):
		if d, err := time.ParseDuration(value); err == nil {
			return clock(d)
		}
	case group == "cause":
		return plainText(lang, value).Said
	case group == "service":
		return serviceNames[value]
	case group == "tag":
		return tagLabel(lang, value)
	}
	return value
}

// unrooted drops the root of a place, "inbox:a/b" -> "a/b"; any other colon is
// the name's: "a/01 Re: Stacks.flac".
func unrooted(value string) string {
	for _, root := range []model.Root{model.RootInbox, model.RootLibrary, model.RootTrash, model.RootStaging, model.RootWork, model.RootBackup, model.RootArtists} {
		if rest, ok := strings.CutPrefix(value, string(root)+":"); ok {
			return rest
		}
	}
	return value
}

// led puts a lead before a problem: "Kontor kann nichts einlagern:". That it
// did not work is not said twice: an unknown error has the lead alone.
func led(key string, p problemText) problemText {
	if p.unknown {
		if key == failedLead {
			return p
		}
		p.Said = ""
	}
	p.Lead = key
	return p
}

// noteSaid is the note of a change as a part of another text. That has no room
// to fold, so words that are not known stay as they are.
type noteSaid string

func (n noteSaid) in(lang i18n.Lang) string {
	if w, _ := wordingOf(string(n)); w == nil {
		return string(n)
	}
	return plainText(lang, string(n)).Said
}
