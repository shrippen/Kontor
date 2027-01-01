package web

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/drivers/navidrome"
	"kontor/internal/files"
	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/paths"
	"kontor/internal/repos"
	"kontor/internal/services/albumcare"
	"kontor/internal/services/auth"
	"kontor/internal/services/bookcare"
	"kontor/internal/services/books"
	"kontor/internal/services/change"
	"kontor/internal/services/discover"
	"kontor/internal/services/fetch"
	"kontor/internal/services/history"
	"kontor/internal/services/inbox"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
	"kontor/internal/services/lyrics"
	"kontor/internal/services/originals"
	"kontor/internal/services/prepare"
	"kontor/internal/services/waiting"
	"kontor/internal/services/watch"
)

// declared is an error of a package that does not export it: the words it is
// made of must still be in the package's source, else this turns red.
func declared(t *testing.T, pkg, words string, args ...any) error {
	t.Helper()
	names, _ := filepath.Glob(filepath.Join("..", pkg, "*.go"))
	for _, name := range names {
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(src), `"`+words) {
			return fmt.Errorf(words, args...)
		}
	}
	t.Errorf("%s does not say %q any more", pkg, words)
	return errors.New(words)
}

// webCases are refused requests.
func webCases(t *testing.T) []saidAs {
	_, number := strconv.ParseInt("x", 10, 64)
	return []saidAs{
		{errNoPage, "Diese Seite oder Datei gibt es nicht."},
		{errors.New(formTooLarge), "zu groß"},
		{errors.New(formIncomplete), "nicht rechtzeitig"},
		{errors.New(formUnreadable), "nicht lesen"},
		{errors.New(formMultipart), "nimmt diese Seite nicht an"},
		{number, "nicht lesen"},
		{declared(t, "web", "no such kind"), "Diese Art"},
		{errors.New("Forbidden"), "nicht erlaubt"},
		{errors.New("cross-origin request detected from Sec-Fetch-Site header"), "nicht erlaubt"},
		{errNoMethod, "nimmt so eine Anfrage nicht an"},
	}
}

// serviceCases are errors of outside services.
func serviceCases(t *testing.T) []saidAs {
	return []saidAs{
		{fmt.Errorf("%w: %w", declared(t, "services/change", "no book is stored or taken back while the music is not there"), change.ErrLibrary), "Es liegt an der Musik: Das ist nicht die Bibliothek"},
		{model.ErrProRequired, "Last.fm verlangt dafür ein Pro-Konto."},
		{model.ErrKeyRefused, "lehnt den Schlüssel ab"},
		{navidrome.ErrRefused, "Navidrome hat die Anfrage abgelehnt."},
		{musicbrainz.ErrCut, "mehr Veröffentlichungen"},
		{declared(t, "drivers/navidrome", "the request failed"), "nicht erreichbar"},
	}
}

// requestCases are what a request is refused with.
func requestCases(t *testing.T) []saidAs {
	const gone = "Das gibt es nicht (mehr)."
	return []saidAs{
		{inbox.ErrNoFolder, "im Eingang nicht"},
		{waiting.ErrNoFolder, "im Eingang nicht"},
		{inbox.ErrNoLane, gone},
		{library.ErrNoFolder, gone},
		{library.ErrNoEdit, gone},
		{books.ErrNoBackup, gone},
		{watch.ErrNoRelease, gone},
		{library.ErrNoArtist, gone},
		{auth.ErrTokenRight, "nur lesen oder schreiben"},
		{auth.ErrNoToken, "Token"},
		{auth.ErrSignedOut, "abgemeldet"},
		{auth.ErrTokenName, "Gib dem Token einen Namen"},
		{inbox.ErrNoRelease, "braucht es eine Ausgabe"},
		{inbox.ErrBootleg, "in bootleg"},
		{inbox.ErrNoPlan, "nicht die neueste"},
		{books.ErrReadOnly, "abgeschaltet"},
		{inbox.ErrFull, "zu viele"},
		{jobs.ErrFull, "zu viele"},
		{inbox.ErrUnchosen, "welcher Titel"},
		{prepare.ErrTwice, "Kein Titel zweimal"},
		{prepare.ErrNoTrack, "welcher Titel"},
		{inbox.ErrNoPairing, "neu ein"},
		{waiting.ErrNoDraft, "neu ein"},
		{inbox.ErrSource, "Webseite"},
		{waiting.ErrAddress, "Discogs"},
		{waiting.ErrNoDiscogs, "Token"},
		{waiting.ErrDraft, "in einem Eintrag nicht"},
		{history.ErrNotNow, "mit dieser Änderung nicht"},
		{books.ErrSeries, "zwei Nummern"},
		{bookcare.ErrSeveral, "nicht alle dieselbe"},
		{bookcare.ErrPartList, "ohne Semikolon"},
		{books.ErrDraft, "Feld des Buchs"},
		{books.ErrSettled, "nicht die neueste Antwort"},
		{repos.ErrNoOffer, "Bild gibt es nicht"},
		{books.ErrProblem, "nicht ein einzelnes Buch"},
		{books.ErrLate, "gerade bearbeitet"},
		{originals.ErrNotReady, "noch nicht so weit"},
		{declared(t, "services/originals", "not all is read just now"), "nicht alles gelesen"},
		{declared(t, "services/originals", "changed since the check"), "seit der Prüfung"},
		{bookcare.ErrNoneBack, "nichts mehr zurückzunehmen"},
		{bookcare.ErrNonePicked, "Wähle zuerst"},
		{albumcare.ErrNonePicked, "Wähle zuerst"},
		{albumcare.ErrNoLoud, "Wähle zuerst"},
		{albumcare.ErrBusy, "Ein anderer Durchgang"},
		{albumcare.ErrLoudBusy, "Ein anderer Durchgang"},
		{albumcare.ErrOtherDisc, "andere Disc"},
		{albumcare.ErrNoGroup, "Schreibweisen"},
		{albumcare.ErrNoPick, "doppelten Alben"},
		{watch.ErrSince, "2026-12-23"},
		{watch.ErrQuery, "Namen"},
		{lyrics.ErrStale, "Liedtexte"},
		{lyrics.ErrSkipped, "Nicht alle Texte"},
		{lyrics.ErrUnclear, "Zeichenkodierung"},
		{lyrics.ErrFixed, "nicht ändern"},
		{lyrics.ErrBadTime, "Zeitangabe"},
		{lyrics.ErrEmpty, "Text ist leer"},
		{jobs.ErrGivenUp, "dreimal"},
		{library.ErrStale, "Formular neu"},
		{library.ErrNoPlace, "keinen eigenen Ordner"},
		{library.ErrNoSave, "kontor.yaml"},
		{library.ErrTagName, "Tag"},
		{library.ErrSharedValue, "Discs"},
		{library.ErrPicture, "JPEG"},
		{library.ErrNoChoice, "Wähle zuerst ein Bild"},
		{library.ErrFull, "Bilder"},
		{library.ErrNotRelease, "MusicBrainz-Ausgabe"},
		{library.ErrNoCompare, "Vergleichen"},
		{declared(t, "web", "part of a run over many"), "Durchgang"},
		{declared(t, "web", "the book would go back to auto"), "auto"},
		{declared(t, "web", "the library cannot be written just now"), "beschreiben"},
		{files.ErrNoPlayer, "abspielen"},
		{declared(t, "services/change", "a misnamed file that keeps its name takes no tags"), "falsch benannte"},
		{discover.ErrSuggestion, gone},
	}
}

// entryCases are wrong inputs of an entry at MusicBrainz.
func entryCases(t *testing.T) []saidAs {
	return []saidAs{
		{declared(t, "services/waiting", "%w: barcode %q, need 8 to 14 digits or %q", waiting.ErrDraft, "123", model.NoBarcode), "Barcode „123“"},
		{declared(t, "services/waiting", "%w: date %q, need 2026, 2026-12 or 2026-12-23", waiting.ErrDraft, "1.2."), "Datum „1.2.“"},
		{declared(t, "services/waiting", "%w: country %q, need two letters", waiting.ErrDraft, "Deu"), "Land „Deu“"},
		{declared(t, "services/waiting", "%w: not from the bookmarklet", waiting.ErrDraft), "Lesezeichen"},
		{declared(t, "services/waiting", "%w: %q is no album of VGMdb", waiting.ErrDraft, "x"), "kein Album von VGMdb"},
		{declared(t, "services/waiting", "%w: no title found on the page", waiting.ErrDraft), "kein Titel"},
	}
}

// fetchCases are errors of downloads.
func fetchCases() []saidAs {
	return []saidAs{
		{fetch.ErrNoKey, "openssl rand -base64 32"},
		{fetch.ErrReadOnly, "read_only"},
		{fetch.ErrBusy, "geht gerade in den Eingang"},
		{fmt.Errorf("%w: %s", fetch.ErrLong, "Name"), "zu lang"},
		{fetch.ErrNotNow, "gerade nicht"},
		{fetch.ErrEmpty, "Künstler und Titel"},
		{fetch.ErrAddress, "http"},
		{fetch.ErrNoHit, "Treffer"},
	}
}

// libraryCases are errors of scans, originals and books.
func libraryCases(t *testing.T) []saidAs {
	return []saidAs{
		{library.ErrNoScan, "kontor scan"},
		{library.ErrNotLibrary, "kontor adopt"},
		{library.ErrEmpty, "keine Musik"},
		{declared(t, "services/books", "no books in the library; is it mounted?"), "keine Bücher"},
		{declared(t, "services/originals", "the library is empty; is it mounted?"), "keine Bücher"},
		{declared(t, "services/originals", "none of the known originals is in backup; is it mounted?"), "Keines"},
		{declared(t, "services/change", "backup is not the folder this change began in; is it mounted?"), "nicht der Ordner"},
		{declared(t, "services/change", "backup lacks the file Kontor knows it by; is it mounted?"), "fehlt die Datei"},
		{originals.ErrNoDecoder, "Originale lassen sich nicht prüfen"},
		{declared(t, "services/originals", "nothing can be checked while not all is read"), "alles gelesen"},
		{fmt.Errorf("%w: %s: %w", declared(t, "services/originals", "the file cannot be read"), "/a/b.m4b", syscall.EBADF), "nicht lesen"},
		{declared(t, "services/originals", "changed while the check ran"), "seit der Prüfung"},
		{declared(t, "services/books", "the name of a file is not UTF-8, rename it"), "UTF-8"},
		{declared(t, "services/books", "the fields changed while the preview was made: make it again, the joined file is kept"), "Mach sie neu"},
		{declared(t, "services/books", "ffmpeg is missing: the files cannot be joined"), "zusammenfügen"},
		{declared(t, "services/books", "the chapters taken do not fit the files any more: take their own"), "Kapitel"},
		{declared(t, "services/books", "the cover of Audible is not there any more: look the book up again, or take that of the files"), "Cover"},
		{declared(t, "services/books", "the file is damaged"), "beschädigt"},
		{fmt.Errorf("%w for %s: 1 MB free, 2 MB needed", declared(t, "services/books", "too little room"), "work"), "Zu wenig Speicherplatz"},
		{declared(t, "services/books", "the files of the book still change"), "ändern sich noch"},
		{declared(t, "services/books", "the inbox cannot be read"), "Eingang lässt sich nicht lesen"},
		{declared(t, "services/books", "a link to nothing"), "ins Leere"},
		{books.ErrMixed, "verschiedene Alben"},
		{declared(t, "drivers/ffmpeg", "ffmpeg cannot decode the file"), "ffmpeg"},
		{books.ErrNoWords, "Autor oder Titel"},
		{books.ErrASIN, "ASIN"},
		{declared(t, "services/books", "the answer could not be kept"), "nicht speichern"},
		{declared(t, "files/audio", "writing the tags damaged the sound (disk full?)"), "Ton"},
		{declared(t, "files/apply", "more than %d pictures", 9), "zu viele Bilder"},
		{declared(t, "files/apply", "moving to another file system needs rsync"), "rsync"},
		{apply.ErrEnding, "Endung"},
	}
}

// ruleErrors are errors of the rules of kontor.yaml.
func ruleErrors(t *testing.T) []saidAs {
	return []saidAs{
		{fmt.Errorf("%w %d (x): %w", paths.ErrRule, 1, declared(t, "paths", "unknown field $%s", "foo")), "Unbekanntes: $foo"},
		{declared(t, "paths", "{ is not closed"), "Klammer"},
		{declared(t, "paths", "%%%s needs {…}", "if"), "%if hat"},
		{declared(t, "paths", "a folder without a name"), "braucht einen Namen"},
		{paths.ErrMerge, "Baukasten"},
		{declared(t, "paths", "%w %d: the last rule, and only the last, has no \\\"when\\\"", paths.ErrRule, 2), "letzte Regel"},
		{declared(t, "paths", "%w: paths.rules is empty, see kontor.example.yaml", paths.ErrRule), "leer"},
		{declared(t, "plan", "genre rules: empty name in drop"), "Genre-Regeln"},
		{declared(t, "plan", "tag rules: %q is empty or there twice", "x"), "Tag-Regeln"},
	}
}

// restCases are errors only the source knows, one for each of restWordings.
func restCases() []saidAs {
	var cases []saidAs
	for words, want := range map[string]string{
		"path outside the configured folders: inbox:a":                             "Fehler in Kontor",
		"the content to write is not the one planned":                              "Fehler in Kontor",
		"the folder of joined books is only copied from: work:a":                   "Fehler in Kontor",
		"a file of backup only goes to the trash and back: move backup:a to a":     "Fehler in Kontor",
		"the folder of artist pictures takes only pictures, from and to the trash": "Fehler in Kontor",
		`unknown step "x"`: "Fehler in Kontor",
		"open /a: a link, or neither a file nor a folder":                               "keine normale Datei",
		"only a plain file can go to another file system":                               "keine normale Datei",
		"a.flac is not an ordinary file":                                                "keine normale Datei",
		"the source changed during the move":                                            "beim Verschieben",
		"written to during the check":                                                   "schreibt noch",
		"the folder was written to":                                                     "schreibt noch",
		"cannot check the sound of this format":                                         "Dateiformat",
		"file is cut short or broken":                                                   "beschädigt",
		`this tag has a size of 64 bits, which no tag needs: "x"`:                       "beschädigt",
		"no picture read from the track":                                                "Bild ließ sich nicht",
		`"a.flac": it went while Kontor looked`:                                         "fehlt",
		"the drive does not answer":                                                     "zu lange",
		"the text is too long":                                                          "zu lang",
		"the encoding of the text is not clear":                                         "UTF-8",
		"the book lies in that folder already; a name of the m4b alone is not changed":  "schon in diesem Ordner",
		`a file Kontor left half written lies with the book: "a"`:                       "halb geschrieben",
		`cannot plan: no files in "a"`:                                                  "nicht planen",
		"the change is done, but the folder cannot be read: Ann/Fog: permission denied": "Dateien sind geändert",
		"copy library:x.m4a: writing the tags damaged the sound (disk full?): .kontor-x.m4a: file is cut short or broken": "Platte voll",
		`cannot plan: one album, two folders: "A/B/CD 01" and "A/B/CD 02"`:                                                "zwei Ordner",
		`cannot plan: "a" is a file Kontor left half written`:                                                             "halb geschrieben",
		`change 1: its library is not in kontor.yaml: "x"`:                                                                "nicht mehr in kontor.yaml",
		"on this disk both names are the same folder: a, A":                                                               "derselbe Ordner",
		"there is nothing to hand over":                                                                                   "keine Musik",
		"stopped before the files were in the inbox":                                                                      "unterbrochen",
		"release has no audio tracks":                                                                                     "keine Titel",
		"a stored secret cannot be read: is it another key than before?":                                                  "Zugang",
		"the form lacks a field, or what the page showed there: load the page again":                                      "nicht lesen",
		"no folder chosen": "Wähle zuerst",
		"path rule: replace: the patterns are too large":                                  "zu groß",
		"path rule 1 (a/b): the path is too long: more than 4096 bytes":                   "zu groß",
		"the aliases in kontor.yaml stand for too much":                                   "Verweise",
		"path rule 1: artist: what should it contain?":                                    "Bedingung",
		"the rules do not fit into kontor.yaml: only comments differ":                     "nur in Kommentaren",
		"the rules do not fit into kontor.yaml":                                           "nicht in kontor.yaml schreiben",
		"more than one document":                                                          "nicht in kontor.yaml schreiben",
		"change 4 is newer and should go back first":                                      "neuere Änderung",
		`artist_language: countries: "UK" is no two-letter country code such as DE or GB`: "Künstlernamen",
		"deezer search: too many requests":                                                "überlastet",
		`audible search "a" "b": too many requests`:                                       "überlastet",
		"discogs release 1: token refused":                                                "Token",
		"discogs release 1: no such release":                                              "Discogs kennt",
		"not in the Audible shop of this region":                                          "ASIN",
		"a search needs the album, and its artist or number of tracks":                    "Albumname",
		"a search needs author or title":                                                  "Autor oder Titel",
		"no picture that can be a cover: 1 × 1 pixels":                                    "als Cover",
		"no picture there":                                                                "Bild gibt es nicht",
		"fpcalc is missing":                                                               "fpcalc fehlt",
		"keyfinder-cli was stopped":                                                       "keyfinder-cli wurde abgebrochen",
		"fpcalc: output over 1 bytes":                                                     "nichts Brauchbares",
		"rsync is missing":                                                                "rsync",
		"chapter 2 does not start after the one before":                                   "Kapitel",
		"no files to join":                                                                "Fehler in Kontor",
		"the m4b is wrong: 2 audio streams":                                               "nicht wie geplant",
		"path outside the configured folders by a link: library:Test Duo/Night":           "Verknüpfung",
		"files changed since: path outside the configured folders by a link: inbox:a":     "Kontor kann die Änderung nicht zurückdrehen",
		"chapter at 1h0m0s: the book ends at 30s":                                         "die der Dateien",
		"acoustid: unreadable answer":                                                     "AcoustID",
		"last.fm x: error 1":                                                              "Last.fm",
		`cover "x": status 500`:                                                           "Bild ließ",
		"answer too long":                                                                 "Dienst",
	} {
		cases = append(cases, saidAs{errors.New(words), want})
	}
	return cases
}

// pluginCases are what a plugin says, and what keeps one from its work.
func pluginCases() []saidAs {
	var cases []saidAs
	for words, want := range map[string]string{
		"took too long":                                      "zu lange gebraucht",
		"speaks another protocol version":                    "Aktualisier",
		"the plugin left something that is no plain file: a": "keine normale Datei",
		"ended without done":                                 "Plugin",
		"plugin x auth: the plugin reports: nicht angemeldet; stderr: INFO start\nINFO api":                         "„nicht angemeldet“",
		"plugin x search: the plugin reports: the request failed":                                                   "„the request failed“",
		"plugin x: plugin.yaml: no command":                                                                         "eingerichtet",
		`plugin x describe: exec: "/config/plugins/x/run": stat /config/plugins/x/run: no such file or directory`:   "eingerichtet",
		"plugin x auth: ended without done; stderr: kontor: sandbox: run /p/venv/bin/dl: no such file or directory": "eingerichtet",
		"plugin x auth: ended without done; stderr: kontor: sandbox: /config/.pyenv/versions/3.12.8/bin/python3.12 lies outside the plugin folder and the system folders; make the ve…": "python3 -m venv",
		"plugin x fetch: took too long; stderr: warn: ffprobe: executable file not found in $PATH":                                                                                      "zu lange gebraucht",
		"plugin x fetch: the plugin reports: ; stderr: INFO":                                                                                                                            "nicht richtig gearbeitet",
		"plugin x auth: the plugin reports: nicht angemeldet":                                                                                                                           "„nicht angemeldet“",
		"plugin x search: status 1: y": "Plugin",
	} {
		cases = append(cases, saidAs{errors.New(words), want})
	}
	return cases
}

// Each error a page says is a sentence in the owner's language.
func TestPlainPages(t *testing.T) {
	cases := [][]saidAs{webCases(t), serviceCases(t), requestCases(t), entryCases(t), fetchCases(), libraryCases(t), ruleErrors(t), restCases(), pluginCases()}
	var all []saidAs
	for _, some := range cases {
		all = append(all, some...)
	}
	checkSaid(t, all, slices.Concat(composedWordings, pageWordings, restWordings))
}
