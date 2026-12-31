package web

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"kontor/internal/drivers/audible"
	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/files"
	"kontor/internal/files/apply"
	"kontor/internal/files/audio"
	"kontor/internal/i18n"
	"kontor/internal/match"
	"kontor/internal/model"
	"kontor/internal/paths"
	"kontor/internal/plan"
	"kontor/internal/services/books"
	"kontor/internal/services/change"
	"kontor/internal/services/inbox"
	"kontor/internal/services/prepare"
	"kontor/internal/testkit"
)

const plainRelease = "11111111-1111-1111-1111-111111111111"

// planErr is what a preview of a folder of the inbox fails with, as the
// program plans it: MusicBrainz answers each request with status and body.
func planErr(t *testing.T, folder string, files, status int, body string, origin model.ChangeOrigin) error {
	t.Helper()
	folders := testkit.Folders(t)
	root := folders[model.RootInbox]
	testkit.Album(t, folders, fog, ".flac", files)
	if err := os.MkdirAll(filepath.Join(root, "preview", "Empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	mb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(mb.Close)
	rules := prepare.Rules{Books: []string{"preview/Books"}}
	planner := prepare.New(folders, testkit.Unpaced(musicbrainz.New(mb.URL, "test")), nil, nil, nil, rules)
	_, err := planner.PreviewPaired(context.Background(), folder, plainRelease, origin, prepare.PreviewAdd, "", nil, nil)
	if err == nil {
		t.Fatal("the preview worked")
	}
	return err
}

// releaseOf is a release with so many tracks.
func releaseOf(tracks int) string {
	var out []string
	for i := range tracks {
		out = append(out, `{"position":`+strconv.Itoa(i+1)+`,"title":"T","recording":{"id":"r"}}`)
	}
	return `{"id":"` + plainRelease + `","title":"Fog","media":[{"position":1,"track-count":` + strconv.Itoa(tracks) + `,"tracks":[` + strings.Join(out, ",") + `]}]}`
}

// saidAs is an error and a part of the German sentence it gets.
type saidAs struct {
	err  error
	want string
}

const fog = "preview/Fog"

func wrapped(err error, detail string) error { return fmt.Errorf("%w: %s", err, detail) }

func stepped(err error) error { return fmt.Errorf("copy library:Ann/Fog/01.flac: %w", err) }

func lasting(length string) time.Duration {
	d, _ := time.ParseDuration(length)
	return d
}

// assignErr is why these files cannot be told apart by a release of two tracks.
func assignErr(t *testing.T, files ...model.Track) error {
	t.Helper()
	track := func(title, number, length string) model.ReleaseTrack {
		return model.ReleaseTrack{Tags: model.Tags{model.TagTitle: {title}, model.TagTrack: {number}}, Length: lasting(length)}
	}
	_, err := match.Assign(files, []model.ReleaseTrack{track("Harbour", "1", "1m40s"), track("Gulls", "2", "5m0s")})
	if err == nil {
		t.Fatal("assigned")
	}
	return err
}

// unsettledErr is why two files without tags cannot be told apart by two
// tracks of one length.
func unsettledErr(t *testing.T) error {
	t.Helper()
	track := model.ReleaseTrack{Tags: model.Tags{}, Length: lasting("1m40s")}
	files := []model.Track{inboxFile("a.flac", "", "", "1m40s"), inboxFile("b.flac", "", "", "1m40s")}
	_, err := match.Assign(files, []model.ReleaseTrack{track, track})
	if err == nil {
		t.Fatal("assigned")
	}
	return err
}

func inboxFile(name, title, number, length string) model.Track {
	tags := model.Tags{}
	if title != "" {
		tags[model.TagTitle] = []string{title}
	}
	if number != "" {
		tags[model.TagTrack] = []string{number}
	}
	return model.Track{Place: model.Place{Root: model.RootInbox, Rel: fog + "/" + name}, Tags: tags, Length: lasting(length)}
}

// searchCases are errors of the search and of MusicBrainz.
func searchCases(t *testing.T) []saidAs {
	return []saidAs{
		{planErr(t, fog, 3, http.StatusOK, releaseOf(2), model.OriginOwner), "Der Ordner hat 3 Titel, diese Ausgabe 2."},
		{planErr(t, fog, 2, http.StatusOK, releaseOf(3), model.OriginAuto), "Im Ordner fehlen 1 von 3 Titeln."},
		{planErr(t, "preview/Books/Fog", 1, http.StatusOK, releaseOf(1), model.OriginOwner), "ist für Hörbücher"},
		{planErr(t, "preview/Empty", 1, http.StatusOK, releaseOf(1), model.OriginOwner), "keine Audiodateien"},
		{planErr(t, fog, 1, http.StatusServiceUnavailable, "", model.OriginOwner), "MusicBrainz ist gerade überlastet."},
		{planErr(t, fog, 1, http.StatusNotFound, "", model.OriginOwner), "MusicBrainz kennt diese Ausgabe nicht."},
		{planErr(t, fog, 1, http.StatusBadRequest, "", model.OriginOwner), "MusicBrainz hat die Anfrage abgelehnt."},
		{fmt.Errorf("release x: %w", &fs.PathError{Op: "dial tcp", Path: "host", Err: syscall.ECONNREFUSED}), "erreicht den Dienst nicht"},
		{fmt.Errorf("release x: %w", context.DeadlineExceeded), "zu lange gedauert"},
		{fmt.Errorf("audible series: %w", model.ErrTooMany), "Audible ist gerade ausgelastet"},
		{fmt.Errorf("audible series: %w: %w", audible.ErrAnswer, errors.New("x")), "Antwort von Audible"},
		{fmt.Errorf("audible series: %w", audible.ErrNoSeries), "keine Reihe mit Bänden"},
		{fmt.Errorf("audible series: status %d", 503), "Status 503"},
		{fmt.Errorf("%w: %q", musicbrainz.ErrID, "abc"), "keine MusicBrainz-ID"},
		{fmt.Errorf("%w: %w", musicbrainz.ErrAnswer, errors.New("x")), "nicht lesbar"},
	}
}

// networkCases are the further ways a service is not reached.
func networkCases(t *testing.T) []saidAs {
	const unreached = "erreicht den Dienst nicht"
	asked := func(err error) error { return fmt.Errorf("release x: %w", err) }
	return []saidAs{
		{asked(&net.DNSError{Err: "no such host", Name: "host"}), unreached},
		{asked(&net.DNSError{Err: "i/o timeout", Name: "host"}), unreached},
		{asked(syscall.ECONNREFUSED), unreached},
		{asked(syscall.ECONNRESET), unreached},
		{asked(os.ErrDeadlineExceeded), unreached},
		{asked(io.ErrUnexpectedEOF), unreached},
		// net/http does not export these two.
		{asked(errors.New("net/http: request canceled")), unreached},
		{asked(errors.New("net/http: TLS handshake timeout")), unreached},
	}
}

// assignCases are errors of files the release cannot be matched to.
func assignCases(t *testing.T) []saidAs {
	return []saidAs{
		{assignErr(t, inboxFile("01.flac", "Gulls", "", "5m0s"), inboxFile("02.flac", "Harbour", "1", "9m0s")), "„02.flac“ dauert 9:00, Titel 1 dieser Ausgabe 1:40."},
		{assignErr(t, inboxFile("01.flac", "", "2", "1m40s"), inboxFile("02.flac", "", "2", "1m40s")), "„01.flac“ hat Nr. 2, in der Ausgabe ist es 1."},
		{assignErr(t, inboxFile("01.flac", "Gulls", "", "1m40s")), "„01.flac“ heißt „Gulls“ wie Titel 2 der Ausgabe, nicht wie Titel 1."},
		{unsettledErr(t), "Bei „a.flac“ passt nichts"},
		{assignErr(t, inboxFile("a", "", "", ""), inboxFile("b", "", "", ""), inboxFile("c", "", "", "")), "Der Ordner hat 3 Titel, diese Ausgabe 2."},
	}
}

// prepareCases are errors of planning an import.
func prepareCases(t *testing.T) []saidAs {
	return []saidAs{
		{prepare.ErrNoNames, "weder Album noch Künstler"},
		{errors.New(model.FolderProblem{Kind: model.ProblemNameless}.String()), "weder Album noch Künstler"},
		{fmt.Errorf("%w: %w", prepare.ErrUnlike, assignErr(t, inboxFile("01.flac", "Gulls", "", "1m40s"))), "lassen sich keiner Ausgabe zuordnen"},
		{wrapped(prepare.ErrOtherRelease, "library:Ann/Fog/01.flac"), "gehört zu einer anderen Ausgabe"},
		{wrapped(prepare.ErrNumbers, "library:Ann/Fog/01.flac"), "eigene Nummer"},
		{wrapped(prepare.ErrNothingLacks, "Ann/Fog"), "Nichts zu ergänzen"},
		{wrapped(prepare.ErrElsewhere, "the album lies in Ann/Fog, the rules give Ann/Mist"), "Ordnerregeln"},
		{fmt.Errorf("%w: the page names release x", prepare.ErrNoThere), "kein Album, das dieser Ordner ersetzen könnte"},
		{wrapped(prepare.ErrNested, "Ann/Fog/x"), "Unterordner"},
		{wrapped(prepare.ErrInside, "a and b"), "ineinander"},
		{prepare.ErrPairing, "Ordne die Titel neu zu."},
		{inbox.ErrNoShelve, "gerade nicht"},
		{inbox.ErrNoSplit, "nicht teilen"},
		{inbox.ErrMoved, "Such noch einmal."},
	}
}

// changeCases are errors of carrying a change out.
func changeCases() []saidAs {
	return []saidAs{
		{wrapped(change.ErrChanged, "library:a to trash:b"), "nicht mehr so"},
		{fmt.Errorf("%w: %w: %s", change.ErrChanged, change.ErrNoOriginal, "trash:a"), "nicht mehr im Papierkorb"},
		{fmt.Errorf("%w: %w: %s", change.ErrChanged, change.ErrBlocked, "inbox:a"), "liegt schon eine andere Datei"},
		// As a change that cannot be turned around stores it.
		{fmt.Errorf("%w: %w by a link: inbox:a", change.ErrChanged, files.ErrOutside), "Verknüpfung"},
		{&change.TakenError{Folder: "Ann/Fog"}, "Den Ordner „Ann/Fog“ hat schon ein anderes Album."},
		{wrapped(change.ErrOccupied, "preview/Fog"), "Am Ziel gibt es den Ordner schon"},
		{wrapped(change.ErrImported, "Ann/Fog (change 3)"), "schon eingelagert"},
		{change.ErrOutdated, "Mach eine neue Vorschau."},
		{change.ErrSuperseded, "neuere Vorschau"},
		{change.ErrState, "gerade nicht"},
		{change.ErrLibrary, "eingehängt"},
		{change.ErrInbox, "der Eingang"},
		{change.ErrNewLibrary, "kontor adopt"},
		{fmt.Errorf("%w; see change 3 in the history", change.ErrUnfinished), "frühere Änderung"},
		{stepped(change.ErrCopy), "Kopie"},
		{stepped(errors.New("the copy differs from the source")), "Kopie"},
		{change.ErrNoTrash, "Papierkorb fehlt"},
		{wrapped(change.ErrUsed, "Ann/Fog (change 3)"), "schon einmal"},
		{change.ErrReassigned, "Mach eine neue Vorschau."},
		{change.ErrKept, "geschützt"},
		{errors.New(model.NoteRestored), "wiederhergestellt"},
	}
}

// applyCases are errors of the writer.
func applyCases() []saidAs {
	return []saidAs{
		{stepped(apply.ErrReadOnly), "Nur-Lese"},
		{stepped(apply.ErrExists), "Am Ziel liegt schon eine Datei"},
		{stepped(apply.ErrLink), "Verknüpfung"},
		{stepped(apply.ErrVerify), "Tags"},
		{stepped(apply.ErrPeople), "Mitwirkenden"},
		{stepped(apply.ErrOdd), "Tag"},
		{stepped(apply.ErrBusy), "Ein anderer Lauf von Kontor schreibt gerade."},
		{stepped(apply.ErrFolder), "Musikordner fehlt"},
		{&change.EndingError{File: "01.flac"}, "Endung"},
		{stepped(syscall.ENOSPC), "Der Speicherplatz ist voll."},
		{stepped(syscall.EDQUOT), "Der Speicherplatz ist voll."},
		{stepped(syscall.EACCES), "keine Rechte"},
		{stepped(syscall.EPERM), "keine Rechte"},
		{stepped(syscall.EROFS), "nur lesbar"},
		{stepped(syscall.EIO), "Lesefehler"},
		{stepped(syscall.ENOENT), "fehlt"},
		{fmt.Errorf("read tags: %w", audio.ErrTags), "viel zu groß"},
		{fmt.Errorf("read length: call: %w", errors.New("tags too large")), "viel zu groß"}, // taglib.ErrMemory
	}
}

// ruleCases are errors of the rules, the plan and the books.
func ruleCases() []saidAs {
	return []saidAs{
		{wrapped(paths.ErrTags, "album"), "In den Tags fehlt etwas"},
		{wrapped(paths.ErrRule, "none fits"), "Ordnerregeln"},
		{fmt.Errorf("%w: two files for %q", plan.ErrPlan, "Ann/Fog/01.flac"), "Zwei Dateien bekämen denselben Namen: „01.flac“."},
		{plan.ErrSame, "schon so"},
		{books.ErrChanged, "Kontor liest ihn neu"},
	}
}

// Each error a search, preview or import may end with is said in words of the
// owner's language; the words are those of the error itself, so a changed
// wording turns this red.
func TestPlainErrors(t *testing.T) {
	checkSaid(t, slices.Concat(searchCases(t), networkCases(t), assignCases(t), prepareCases(t), changeCases(), applyCases(), ruleCases()), storedWordings)
	if got := plainText(i18n.German, "preview: something new"); got.Said != "Das hat nicht geklappt." {
		t.Errorf("unknown: %q", got.Said)
	}
}

// checkSaid wants each case said, as stored with and without the work it was,
// and each wording met by a case: one without would break unseen.
func checkSaid(t *testing.T, cases []saidAs, want []wording) {
	t.Helper()
	hit := map[string]bool{}
	for _, c := range cases {
		text := c.err.Error()
		for _, stored := range []string{text, "preview: " + text, "import: " + text} {
			if got := plainText(i18n.German, stored).Said; !strings.Contains(got, c.want) {
				t.Errorf("%q\n\t got %q\n\twant %q", stored, got, c.want)
				break
			}
		}
		if en := plainText(i18n.Lang("en"), text); en.Original != text || strings.Contains(en.Said, "%!") || strings.HasPrefix(en.Said, "problem.") {
			t.Errorf("%q: %q", text, en.Said)
		}
		if at, _ := wordingOf(text); at != nil {
			hit[at.words.String()] = true
		}
	}

	// A wording without a case here would break unseen.
	// The two of the automatic import are made by a pass, see TestPlainThere.
	// Those of a library of audiobooks, see TestPlainAdopt.
	elsewhere := []string{"problem.there", "problem.named", "problem.adopt", "problem.adopt.empty", "problem.other", "problem.unused"}
	for _, w := range want {
		if !slices.Contains(elsewhere, w.key) && !hit[w.words.String()] {
			t.Errorf("no case for %s: %s", w.key, w.words)
		}
	}
}
