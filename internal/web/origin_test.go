package web_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/files"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/repos"
	"kontor/internal/services/inbox"
	"kontor/internal/services/library"
	"kontor/internal/services/prepare"
	"kontor/internal/testkit"
)

// harbourLyrics has a sure text of the song "Harbour" alone.
type harbourLyrics struct{}

func (harbourLyrics) Each(_ context.Context, q model.LyricQuery, see func(model.Lyric) bool) error {
	if q.Title == "Harbour" {
		see(model.Lyric{Source: model.SourceLRCLIB, Text: "la la", Album: q.Album, Length: q.Length})
	}
	return nil
}

// originWorld is an inbox folder of the two tracks of ferryRelease, searched.
type originWorld struct {
	t       *testing.T
	server  *httptest.Server
	in      *inbox.Service
	folder  string
	folders files.Folders
}

// originOf searches the folder; candidates, if any, take the place of what the
// search found.
func originOf(t *testing.T, folder string, candidates ...model.Candidate) originWorld {
	t.Helper()
	data, err := os.ReadFile("../wrkit/testdata/enhanced.json")
	if err != nil {
		t.Fatal(err)
	}
	mb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/release/"+ferryRelease:
			_, _ = w.Write(data)
		case strings.HasPrefix(r.URL.Path, "/release/"):
			http.NotFound(w, r)
		default:
			_, _ = w.Write([]byte(`{"releases":[]}`))
		}
	}))
	t.Cleanup(mb.Close)

	d := testkit.Database(t)
	folders := testkit.Folders(t)
	for i, title := range []string{"Harbour", "Open Sea"} {
		testkit.Audio(t, filepath.Join(folders[model.RootInbox], folder, strconv.Itoa(i+1)+".flac"), model.Tags{
			"ALBUM": {"Night Ferry"}, "ALBUMARTIST": {"Test Duo"}, "ARTIST": {"Test Duo"}, "TITLE": {title},
			"TRACKNUMBER": {strconv.Itoa(i + 1)}, "COMMENT": {"ripped"}})
	}
	lib := library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t))
	server, in := serveAsking(t, d, lib, folders, func() prepare.Songs { return harbourLyrics{} }, testkit.Unpaced(musicbrainz.New(mb.URL, "test")))
	if err := in.Pass(context.Background(), time.Now().Add(2*neverQuiet), inbox.OnlySearch); err != nil {
		t.Fatal(err)
	}
	searchedNow(t, d)

	if len(candidates) > 0 {
		matches := repos.NewMatches(d)
		all, err := matches.All()
		if err != nil {
			t.Fatal(err)
		}
		found := all[folder]
		found.Candidates = candidates
		if err := matches.Set(found); err != nil {
			t.Fatal(err)
		}
	}
	return originWorld{t, server, in, folder, folders}
}

// takeIn previews the folder as release ("" for its own tags) and stores it.
func (w originWorld) takeIn(release string) {
	w.t.Helper()
	watching(w.t, w.in)
	form := url.Values{"folder": {w.folder}}
	if release != "" {
		form.Set("other", release)
	}
	if got := post(w.t, w.server, "/eingang/vorschau", form, "same-origin"); got != http.StatusSeeOther {
		w.t.Fatalf("preview: %d", got)
	}
	found := changeField.FindStringSubmatch(pageHas(w.t, w.server, storeForm))
	if found == nil {
		w.t.Fatal("no change to store")
	}
	form = url.Values{"folder": {w.folder}, "change": {found[1]}}
	if got := post(w.t, w.server, "/eingang/einlagern", form, "same-origin"); got != http.StatusSeeOther {
		w.t.Fatalf("store: %d", got)
	}
	waitGone(w.t, w.server, ":"+w.folder+"\"")
}

// album returns the address of the only album and its change, once there.
func (w originWorld) album() (string, model.Change) {
	w.t.Helper()
	d := databases[w.server]
	for deadline := time.Now().Add(pageWait); ; time.Sleep(10 * time.Millisecond) {
		all, err := repos.NewAlbums(d).Folders()
		if err != nil {
			w.t.Fatal(err)
		}
		changes, err := repos.NewChanges(d).List(1)
		if err != nil {
			w.t.Fatal(err)
		}
		if len(all) == 1 && len(changes) == 1 && changes[0].State == model.StateApplied {
			return (&url.URL{Path: "/album/" + all[0]}).EscapedPath(), changes[0]
		}
		if time.Now().After(deadline) {
			w.t.Fatal("no album")
		}
	}
}

// shows wants each text in the origin section of the album page, in a language.
func (w originWorld) shows(address, lang string, wants ...string) string {
	w.t.Helper()
	code, body := get(w.t, w.server, address, lang)
	_, section, found := strings.Cut(body, `id="herkunft"`)
	if code != http.StatusOK || !found {
		w.t.Fatalf("%s: %d without the section:\n%s", address, code, body)
	}
	for _, want := range wants {
		text, not := strings.CutPrefix(want, "!")
		if strings.Contains(section, text) == not {
			w.t.Errorf("%s (%s): %q wrong in\n%s", address, lang, want, section)
		}
	}
	return section
}

var ferry = model.Candidate{ReleaseID: ferryRelease, Title: "Night <Ferry>", Artist: "Test & Duo", Year: 2018, Country: "JP", Format: "CD",
	Match: 97.5, BySource: true}

// grouped wants one row for each source, the expected one last, readable
// names and the technical fields folded.
func grouped(t *testing.T, section string) {
	t.Helper()
	row := func(source string) (int, string) {
		cell := `data-label="Quelle">` + source + `</td>`
		if n := strings.Count(section, cell); n != 1 {
			t.Fatalf("%s: %d rows:\n%s", source, n, section)
		}
		at := strings.Index(section, cell)
		text, _, _ := strings.Cut(section[at:], "</tr>")
		return at, text
	}
	file, fileRow := row("aus der Datei")
	brainz, brainzRow := row("MusicBrainz")
	if file > brainz {
		t.Errorf("MusicBrainz is not last:\n%s", section)
	}
	shown, folded, _ := strings.Cut(brainzRow, "<details>")
	if !strings.Contains(fileRow, "Kommentar") || !strings.Contains(shown, "Titel") || strings.Contains(shown, "MUSICBRAINZ_ALBUMID") ||
		!strings.Contains(folded, "<summary>und ") || !strings.Contains(folded, "<code>MUSICBRAINZ_ALBUMID</code>") {
		t.Errorf("rows:\n%s\n%s", fileRow, brainzRow)
	}
}

// The album page says why its release was taken and where each field comes from (#291).
func TestOriginPicked(t *testing.T) {
	other := model.Candidate{ReleaseID: "22222222-2222-3333-4444-555555555555", Title: "<script>other()</script>", Match: 60, Missing: 2, Wide: true}
	w := originOf(t, "preview/Ferry", ferry, other)
	w.takeIn(ferryRelease)
	address, _ := w.album()

	body := w.shows(address, "de", "Du hast sie aus den Kandidaten gewählt.", "Von dir eingelagert", "https://musicbrainz.org/release/"+ferryRelease,
		"Night &lt;Ferry&gt;", "Test &amp; Duo", "&lt;script&gt;", "!<script>other", "97 %", "von der Herkunftsseite genannt",
		"fehlende Titel: 2", "nur über die erweiterte Suche", "Liedtextdateien (lrclib, Titel 1)", "!Die Tags wurden später", "!Dazu wurde nichts")
	if strings.Contains(body, "Harbour") {
		t.Errorf("the report holds a value of a tag:\n%s", body)
	}
	grouped(t, body)
	w.shows(address, "en", "You chose it from the candidates.", "Imported by you", "from the file", "found by the wider search only", "lyric source")
}

func TestOriginEntered(t *testing.T) {
	w := originOf(t, "preview/Ferry")
	w.takeIn("https://musicbrainz.org/release/" + ferryRelease)
	address, _ := w.album()
	w.shows(address, "de", "Ihre ID wurde eingegeben.", "Night Ferry – Test Duo</a> (2018)", "!Kandidaten")
	w.shows(address, "en", "Its ID was entered.")
}

func TestOriginOwnTags(t *testing.T) {
	w := originOf(t, "preview/Ferry")
	// The pages ask for a release; the command line does without one.
	p, err := w.in.Preview(context.Background(), w.folder, "", model.OriginOwner)
	if err != nil {
		t.Fatal(err)
	}
	if err := libraries[w.in][model.MusicLibrary].Apply(p.Change.ID); err != nil {
		t.Fatal(err)
	}
	address, _ := w.album()
	w.shows(address, "de", "Ohne Ausgabe mit den eigenen Tags eingelagert.", "aus der Datei", "!musicbrainz.org/release")
	w.shows(address, "en", "without a release", "from the file")
}

func TestOriginBootleg(t *testing.T) {
	w := originOf(t, "bootleg/Ferry")
	w.takeIn("")
	address, _ := w.album()
	w.shows(address, "de", "Bootleg: keine Ausgabe", "Bootleg-Kennzeichen")
	w.shows(address, "en", "Bootleg: no release")
}

// Kontor takes a sure album in by itself; a tie the preference broke is said.
func TestOriginByItself(t *testing.T) {
	preferred, named := ferry, ferry
	preferred.Preferred, named.Named = true, true
	for name, c := range map[string]struct {
		found  model.Candidate
		de, en string
	}{
		"sure":      {ferry, "Kontor hat sie als sicher erkannt.", "Kontor found it sure."},
		"named":     {named, "nahm Kontor die, die die Tags nennen", "the one the tags name"},
		"preferred": {preferred, "entschied die Vorliebe (prefer_release)", "prefer_release) decided"},
	} {
		t.Run(name, func(t *testing.T) {
			w := originOf(t, "auto/Ferry", c.found)
			watching(t, w.in)
			if err := w.in.Pass(context.Background(), time.Now().Add(2*neverQuiet), inbox.AlsoImport); err != nil {
				t.Fatal(err)
			}
			address, _ := w.album()
			w.shows(address, "de", c.de, "Automatisch eingelagert")
			w.shows(address, "en", c.en, "Imported automatically")
		})
	}
}

// A move keeps the report, an edit of the tags is told, an undo takes it away.
func TestOriginAfterwards(t *testing.T) {
	w := originOf(t, "preview/Ferry", ferry)
	w.takeIn(ferryRelease)
	address, imported := w.album()
	changes := libraries[w.in][model.MusicLibrary]

	var files []plan.Shift
	full, err := changes.Get(imported.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range full.Steps {
		if step.To.Root != model.RootLibrary {
			continue
		}
		files = append(files, plan.Shift{From: step.To.Rel, To: "Moved/Ferry/" + path.Base(step.To.Rel), Sum: step.ToSum})
	}
	move, err := plan.Relocate("Ferry", imported.Folder, "Moved/Ferry", files)
	if err != nil {
		t.Fatal(err)
	}
	move, err = changes.Preview(move, model.OriginOwner)
	if err != nil {
		t.Fatal(err)
	}
	if err := changes.Apply(move.ID); err != nil {
		t.Fatal(err)
	}
	w.shows("/album/Moved/Ferry", "de", "Du hast sie", "!Die Tags wurden später")

	log := repos.NewChanges(databases[w.server])
	edit, err := log.Add(model.Change{Kind: model.ChangeEdit, Folder: "Moved/Ferry", State: model.StatePlanned})
	if err != nil {
		t.Fatal(err)
	}
	// Carried out, so that it has its place after the move.
	if err := log.SetState(edit, model.StateApplied, ""); err != nil {
		t.Fatal(err)
	}
	w.shows("/album/Moved/Ferry", "de", "Die Tags wurden später geändert.", `href="?reiter=verlauf"`)
	w.shows("/album/Moved/Ferry", "en", "Its tags were changed later.")

	// The album is back where it came in: the move is over.
	if err := log.SetState(edit, model.StateUndone, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := changes.Undo(move.ID); err != nil {
		t.Fatal(err)
	}
	w.shows(address, "de", "Du hast sie", "!Die Tags wurden später")

	if err := log.SetState(imported.ID, model.StateUndone, ""); err != nil {
		t.Fatal(err)
	}
	w.shows(address, "de", "Dazu wurde nichts festgehalten.", "!Du hast sie")
}

// A report that cannot be read costs its section, not the page.
func TestOriginUnreadable(t *testing.T) {
	w := originOf(t, "preview/Ferry", ferry)
	w.takeIn(ferryRelease)
	address, _ := w.album()
	if _, err := databases[w.server].Exec("UPDATE reports SET report = 'no json'"); err != nil {
		t.Fatal(err)
	}
	w.shows(address, "de", "Der Bericht ist nicht lesbar.", "!Du hast sie", "!nichts festgehalten")
	w.shows(address, "en", "The report cannot be read.")
}
