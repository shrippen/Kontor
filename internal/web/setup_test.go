package web_test

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"kontor/internal/paths"
	"kontor/internal/repos"
	"kontor/internal/services/library"
	"kontor/internal/services/setup"
	"kontor/internal/settings"
	"kontor/internal/testkit"
)

// setupBench is a server with a kontor.yaml of its own.
type setupBench struct {
	t      *testing.T
	server *httptest.Server
	setup  *setup.Service
	path   string
}

func newSetupBench(t *testing.T, text string, env ...string) setupBench {
	t.Helper()
	d, dir := testkit.Database(t), t.TempDir()
	path := filepath.Join(dir, "kontor.yaml")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	lib := library.New(repos.NewAlbums(d), repos.NewMark(d), testkit.Folders(t), rules(t))
	out := useSetup(t, d, lib, dir, env...)
	return setupBench{t, serve(t, d, lib), out, path}
}

// untouched says whether kontor.yaml is as it was.
func (b setupBench) untouched() {
	b.t.Helper()
	if data, err := os.ReadFile(b.path); err != nil || string(data) != folderLines {
		b.t.Errorf("kontor.yaml holds %q %v", data, err)
	}
}

func (b setupBench) send(path string, want int, pairs ...string) string {
	b.t.Helper()
	form := url.Values{}
	for i := 0; i+1 < len(pairs); i += 2 {
		form.Add(pairs[i], pairs[i+1])
	}
	code, body := send(b.t, b.server.URL, tokens[b.server], path, "", form)
	if code != want {
		b.t.Fatalf("%s: %d, want %d\n%s", path, code, want, body[strings.Index(body, "<main"):])
	}
	return body
}

func (b setupBench) shows(path, lang string, wants ...string) string {
	b.t.Helper()
	code, body := get(b.t, b.server, path, lang)
	if code != http.StatusOK {
		b.t.Fatal(path, code, body)
	}
	for _, want := range wants {
		if !strings.Contains(body, want) {
			b.t.Errorf("%s lacks %q", path, want)
		}
	}
	return body
}

var (
	setupTopic = regexp.MustCompile(`href="(/einstellungen/[a-z]+)"`)
	noText     = regexp.MustCompile(`\b(?:setup|problem)\.[a-z]+[.a-z_A-Z]*`)
)

const shelfLines = "libraries:\n  - { name: Bücher, kind: audiobook, library: /b/books, trash: /b/trash, paths: { rules: [{ path: $author/$title }] } }\n"

// Every page of the settings opens, in both languages, with a text for all.
func TestSetupPages(t *testing.T) {
	b := newSetupBench(t, folderLines+shelfLines, "KONTOR_LASTFM_KEY", "s3cret")
	for _, lang := range []string{"de", "en"} {
		start := b.shows("/einstellungen", lang)
		links := setupTopic.FindAllStringSubmatch(start, -1)
		if len(links) != 10 {
			t.Fatalf("%q", links)
		}
		for _, link := range links {
			body := b.shows(link[1], lang, `aria-current="page"`)
			if found := noText.FindString(body); found != "" {
				t.Errorf("%s: %s has no text", link[1], found)
			}
			if strings.Contains(body, "s3cret") {
				t.Error(link[1], "shows a key")
			}
		}
	}
	b.shows("/einstellungen/dienste", "de", "KONTOR_LASTFM_KEY", "aus der Umgebung", "KONTOR_SECRET_KEY")
	b.shows("/wartung/regeln", "de", "Pfadregeln") // the old address
	if code, _ := get(t, b.server, "/einstellungen/nichts", "de"); code != http.StatusNotFound {
		t.Error(code)
	}
}

// Changes of two pages are saved together, after a look and the password.
func TestSetupSave(t *testing.T) {
	b := newSetupBench(t, folderLines)
	b.send("/einstellungen/import", http.StatusOK, "f.sure", "92", "f.tidy", "false")
	b.send("/einstellungen/ordner", http.StatusOK, "f.read_only", "false")
	b.untouched()
	b.shows("/", "de", "3 Änderungen sind vorgemerkt.", `href="/einstellungen"`)
	page := b.shows("/einstellungen/speichern", "de", "Sicher ab", "92", "Nur lesen", `name="passwort"`, "startet Kontor neu")
	stamp := draftStamp.FindStringSubmatch(page)[1]

	b.send("/einstellungen/speichern", http.StatusUnauthorized, "stand", stamp, "passwort", "wrong one!")
	b.untouched()
	b.send("/einstellungen/speichern", http.StatusConflict, "stand", "0", "passwort", password)
	b.untouched()

	body := b.send("/einstellungen/speichern", http.StatusOK, "stand", stamp, "passwort", password)
	for _, line := range []string{"sure: 92\n", "tidy: false\n", "read_only: false\n"} {
		fileHolds(t, b.path, line)
	}
	if n := *restarts[b.setup]; n != 1 {
		t.Error("restarts", n)
	}
	boot := regexp.MustCompile(`data-boot="(\w+)"`).FindStringSubmatch(body)
	if boot == nil || !strings.Contains(b.shows("/einstellungen/start", "de"), boot[1]) {
		t.Error("the page cannot tell when Kontor is back:", body)
	}
}

// What does not work is said in words, beside what was entered.
func TestSetupWrong(t *testing.T) {
	b := newSetupBench(t, folderLines)
	body := b.send("/einstellungen/import", http.StatusBadRequest, "f.sure", "12", "f.tidy", "true")
	for _, want := range []string{"geht von 80 bis 100", `value="12"`, `aria-invalid="true"`} {
		if !strings.Contains(body, want) {
			t.Errorf("lacks %q", want)
		}
	}
	if strings.Count(body, `aria-invalid="true"`) != 1 {
		t.Error("more than one field is marked")
	}
	body = b.send("/einstellungen/bibliothek", http.StatusBadRequest, "name", "a/b", "library", "/x", "trash", "/y")
	if !strings.Contains(body, `value="a/b"`) || !strings.Contains(body, "kein „/“") {
		t.Error(body)
	}
	if b.setup.Count() != 0 {
		t.Error("something is in the draft")
	}
	// A setting of another page does not come along.
	b.send("/einstellungen/import", http.StatusOK, "f.read_only", "false", "f.library", "/other")
	if b.setup.Count() != 0 {
		t.Error("the page of the import changes the folders")
	}
}

func TestSetupKeysAndShelves(t *testing.T) {
	b := newSetupBench(t, folderLines, "KONTOR_SECRET_KEY", base64.StdEncoding.EncodeToString([]byte("0aZ9kQ4mX7tR2wE8uY1iO5pL3sD6fGhJ")))
	b.send("/einstellungen/schluessel", http.StatusOK, "name", "KONTOR_LASTFM_KEY", "wert", "s3cret")
	for _, path := range []string{"/einstellungen/dienste", "/einstellungen/speichern"} {
		if body := b.shows(path, "de", "Last.fm"); strings.Contains(body, "s3cret") {
			t.Error(path, "shows the key")
		}
	}
	b.send("/einstellungen/schluessel", http.StatusBadRequest, "name", "PATH", "wert", "x")
	b.send("/einstellungen/bibliothek", http.StatusOK, "name", "Kinder", "library", "/k/kids", "trash", "/k/trash")
	b.shows("/einstellungen/hoerbuecher", "de", "Kinder", "/k/kids")
	b.shows("/einstellungen/speichern", "de", "Kinder", `name="passwort"`)
	b.send("/einstellungen/verwerfen", http.StatusOK, "was", "libraries")
	saveDraft(t, b.server)
	b.untouched()

	b.send("/einstellungen/import", http.StatusOK, "f.sure", "92", "f.key", "false", "f.key", "true")
	b.send("/einstellungen/verwerfen", http.StatusOK)
	b.shows("/einstellungen/speichern", "de", "nichts vorgemerkt")
}

// An older page in a second tab sends all its fields: only those the owner
// changed there count, and a library goes by its name.
func TestSetupTwoTabs(t *testing.T) {
	second := strings.Replace(strings.TrimPrefix(shelfLines, "libraries:\n"), "Bücher", "Kinder", 1)
	second = strings.NewReplacer("/b/books", "/k/kids", "/b/trash", "/k/trash").Replace(second)
	b := newSetupBench(t, folderLines+"sure: 90\n"+shelfLines+second)
	b.shows("/einstellungen/import", "de", `name="v.sure" value="90"`)
	b.send("/einstellungen/import", http.StatusOK, "f.sure", "95", "v.sure", "90", "f.quiet_for", "1m", "v.quiet_for", "1m")
	b.send("/einstellungen/import", http.StatusOK, "f.sure", "90", "v.sure", "90", "f.quiet_for", "2m", "v.quiet_for", "1m")
	b.shows("/einstellungen/import", "de", `name="v.sure" value="95"`, `name="v.quiet_for" value="2m"`)

	b.send("/einstellungen/bibliothek-entfernen", http.StatusOK, "nummer", "0", "name", "Bücher")
	b.send("/einstellungen/bibliothek-entfernen", http.StatusConflict, "nummer", "0", "name", "Bücher")
	b.send("/einstellungen/hoerbuecher", http.StatusConflict, "v.libraries.0.name", "Bücher", "f.libraries.0.name", "Bücher",
		"v.libraries.0.trash", "/b/trash", "f.libraries.0.trash", "/b/other")
	b.shows("/einstellungen/hoerbuecher", "de", "Kinder", "/k/trash")
}

// What no longer fits together is said, not an error of the server.
func TestSetupNoLongerFits(t *testing.T) {
	b := newSetupBench(t, folderLines+"backup: /o/x\n")
	b.send("/einstellungen/ordner", http.StatusOK, "f.backup", "", "f.library", "/o")
	b.send("/einstellungen/verwerfen", http.StatusBadRequest, "was", "backup")
	b.shows("/einstellungen/speichern", "de", "/o/x")

	if err := os.WriteFile(b.path, []byte(folderLines+"artist_images: /o/pictures\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, body := get(t, b.server, "/einstellungen/speichern", "de"); code >= http.StatusInternalServerError {
		t.Error(code, noText.FindString(body))
	}
}

// The path rules of a library of audiobooks have a page with the builder; what
// is changed there waits in the draft as well.
func TestSetupBookRules(t *testing.T) {
	b := newSetupBench(t, folderLines+shelfLines)
	const page = "/einstellungen/buchregeln?nummer=0"
	b.shows("/einstellungen/hoerbuecher", "de", `href="`+page+`"`)
	body := b.shows(page, "de", "Bücher", `data-words="books"`, "$author/$title", `href="/einstellungen/hoerbuecher" aria-current="page"`)
	stamp := regexp.MustCompile(`name="stand" value="([0-9a-f]+)"`).FindStringSubmatch(body)[1]

	form := []string{"nummer", "0", "name", "Bücher", "stand", stamp, "regeln"}
	send := func(want int, rules string) {
		t.Helper()
		b.send("/einstellungen/buchregeln", want, append(form, rules)...)
	}
	send(http.StatusBadRequest, "paths: [")
	send(http.StatusOK, "paths:\n  rules:\n    # all\n    - path: $author - $title\n")
	send(http.StatusConflict, "paths:\n  rules:\n    - path: $title\n")
	b.shows(page, "de", "# all", "$author - $title")
	saveDraft(t, b.server)
	data, err := os.ReadFile(b.path)
	if err != nil || !strings.Contains(string(data), "$author - $title") || !strings.Contains(string(data), "# all") {
		t.Errorf("%s %v", data, err)
	}
	if code, _ := get(t, b.server, "/einstellungen/buchregeln?nummer=7", "de"); code != http.StatusNotFound {
		t.Error(code)
	}
}

// A draft that no longer fits kontor.yaml is dropped and the page says so,
// whatever was asked for.
func TestSetupDraftGone(t *testing.T) {
	b := newSetupBench(t, folderLines+shelfLines)
	for path, form := range map[string][]string{
		"/einstellungen/import":     {"f.tidy", "true", "v.tidy", "false"},
		"/einstellungen/buchregeln": {"nummer", "0", "name", "Bücher", "regeln", "paths: {}"},
	} {
		b.send("/einstellungen/import", http.StatusOK, "f.sure", "93")
		b.write(folderLines + "\"sure\": 80\n" + shelfLines)
		if body := b.send(path, http.StatusConflict, form...); !strings.Contains(body, "verworfen") {
			t.Error(path, "does not say it")
		}
		b.write(folderLines + shelfLines)
	}
	b.send("/einstellungen/import", http.StatusOK, "f.sure", "93")
	b.write(folderLines + "\"sure\": 80\n" + shelfLines)
	b.shows("/einstellungen/buchregeln?nummer=0", "de", "verworfen", "$author/$title")
}

// outgrown has a draft that no longer fits kontor.yaml, as that was changed by
// hand: pairs are what makes it on page.
func (b setupBench) outgrown(page string, pairs ...string) {
	b.t.Helper()
	b.write(folderLines + shelfLines)
	b.send(page, http.StatusOK, pairs...)
	b.send("/einstellungen/import", http.StatusOK, "f.sure", "93")
	b.write(folderLines + "\"sure\": 80\n" + shelfLines)
}

// Saving a draft that no longer fits says so; kontor.yaml stays.
func TestSetupSaveGone(t *testing.T) {
	b := newSetupBench(t, folderLines+shelfLines)
	b.outgrown("/einstellungen/import", "f.tidy", "false")
	body := b.send("/einstellungen/speichern", http.StatusConflict, "stand", "2", "passwort", password)
	if !strings.Contains(body, "verworfen") {
		t.Error("does not say it")
	}
	if data, err := os.ReadFile(b.path); err != nil || strings.Contains(string(data), "93") {
		t.Errorf("%s %v", data, err)
	}
}

// The pages of the rules say it too, and keep what was typed: the next try
// saves it.
func TestSetupRulesGone(t *testing.T) {
	stampOf := regexp.MustCompile(`name="stand" value="([0-9a-f]+)"`)
	for page, rules := range map[string]string{
		"/einstellungen/pfade":          "paths:\n  rules:\n    - path: $albumartist/$album - $title\n",
		"/einstellungen/tagregeln":      "tags:\n  remove: [comment]\n",
		"/einstellungen/kuenstlernamen": "artist_language:\n  default: original\n",
	} {
		b := newSetupBench(t, folderLines+shelfLines)
		b.outgrown("/einstellungen/import", "f.tidy", "false")
		b.shows(page, "de", "verworfen")

		b.outgrown("/einstellungen/import", "f.tidy", "false")
		form := []string{"stand", "", "regeln", rules, "probiert", rules}
		form[1] = b.stamp(page, stampOf)
		b.outgrown("/einstellungen/import", "f.tidy", "false")
		body := b.send(page+"-speichern", http.StatusConflict, form...)
		if !strings.Contains(body, "verworfen") || strings.Contains(body, "Nicht gespeichert: Die Regeln") {
			t.Error(page, "does not say why nothing was saved")
		}
		b.send(page+"-speichern", http.StatusOK, form...)
		if b.setup.Count() != 1 {
			t.Error(page, "did not take the rules the second time")
		}
	}
}

func (b setupBench) stamp(page string, stampOf *regexp.Regexp) string {
	b.t.Helper()
	found := stampOf.FindStringSubmatch(b.shows(page, "de"))
	if found == nil {
		b.t.Fatal(page, "has no stamp")
	}
	return found[1]
}

// While kontor.yaml itself does not work, as of a slip by hand, the draft is not
// at fault: it waits until the file is right again.
func TestSetupFileBroken(t *testing.T) {
	b := newSetupBench(t, folderLines+shelfLines)
	b.send("/einstellungen/import", http.StatusOK, "f.tidy", "false")
	b.write(folderLines + "sure: 12\n" + shelfLines)

	said := "So, wie sie ist, geht kontor.yaml nicht"
	form := []string{"stand", "1", "passwort", password}
	for _, page := range []string{"/einstellungen/speichern", "/einstellungen/import"} {
		if body := b.send(page, http.StatusConflict, form...); !strings.Contains(body, said) {
			t.Error(page, "does not say it")
		}
	}
	for _, page := range []string{"/einstellungen/pfade", "/einstellungen/tagregeln", "/einstellungen/kuenstlernamen", "/einstellungen/import", "/einstellungen/buchregeln?nummer=0"} {
		if _, body := get(t, b.server, page, "de"); strings.Contains(body, "verworfen") {
			t.Error(page, "blames the draft")
		}
	}
	if b.setup.Count() != 1 {
		t.Error("the draft is gone")
	}

	b.write(folderLines + shelfLines)
	b.shows("/einstellungen/speichern", "de", "1 Änderung ist vorgemerkt")
}

// Rules that are wrong in kontor.yaml are put right on their own page, though the
// file does not work until then. Those that leave it broken are not taken.
func TestSetupRulesRepair(t *testing.T) {
	keep(t, setupAs, t, func(p *setup.Parts) {
		p.Works = func(set settings.Settings) error {
			_, err := paths.New(set.Paths)
			return err
		}
	})
	b := newSetupBench(t, folderLines)
	wrong := folderLines + "paths:\n  rules:\n    - path: $albumartist/%nofunc{$album}/$title\n"
	page, right := "/einstellungen/pfade", "paths:\n  rules:\n    - path: $albumartist/$album/$title\n"
	stampOf := regexp.MustCompile(`name="stand" value="([0-9a-f]+)"`)

	b.write(wrong + "sure: 12\n")
	form := []string{"stand", b.stamp(page, stampOf), "regeln", right, "probiert", right}
	if body := b.send(page+"-speichern", http.StatusConflict, form...); !strings.Contains(body, "geht kontor.yaml nicht") {
		t.Error("does not say that the file is broken")
	}

	b.write(wrong)
	form[1] = b.stamp(page, stampOf)
	b.send(page+"-speichern", http.StatusOK, form...)
	saveDraft(t, b.server)
	if data, err := os.ReadFile(b.path); err != nil || strings.Contains(string(data), "nofunc") {
		t.Errorf("%s %v", data, err)
	}
}

// A library that was only in a draft is gone with it: its rules lead to the
// list of the libraries, which says why.
func TestSetupNewLibraryGone(t *testing.T) {
	b := newSetupBench(t, folderLines+shelfLines)
	add := []string{"name", "Neu", "library", "/b/new", "trash", "/b/newtrash"}
	b.outgrown("/einstellungen/bibliothek", add...)
	code, body := get(t, b.server, "/einstellungen/buchregeln?nummer=1", "de")
	if code != http.StatusConflict || !strings.Contains(body, "verworfen") {
		t.Error(code, "does not say it")
	}
	b.outgrown("/einstellungen/bibliothek", add...)
	body = b.send("/einstellungen/buchregeln", http.StatusConflict, "nummer", "1", "name", "Neu", "stand", "1", "regeln", "paths: {}")
	if !strings.Contains(body, "verworfen") {
		t.Error("sending its rules does not say it")
	}
}

// An address without a number is refused with a page, as any other.
func TestSetupBookRulesNoNumber(t *testing.T) {
	b := newSetupBench(t, folderLines+shelfLines)
	code, body := get(t, b.server, "/einstellungen/buchregeln", "de")
	if code != http.StatusNotFound || !strings.Contains(body, "<html") {
		t.Errorf("%d %q", code, body)
	}
}

func (b setupBench) write(text string) {
	b.t.Helper()
	if err := os.WriteFile(b.path, []byte(text), 0o600); err != nil {
		b.t.Fatal(err)
	}
}

// Rules with a name others refer to change for their library alone.
func TestSetupBookRulesNamed(t *testing.T) {
	b := newSetupBench(t, folderLines+`libraries:
  # both alike so far
  - { name: A, kind: audiobook, library: /b/a, trash: /b/ta, paths: &r { rules: [{ path: $author/$title }] } }
  - { name: B, kind: audiobook, library: /b/b, trash: /b/tb, paths: *r }
`)
	stamp := regexp.MustCompile(`name="stand" value="([0-9a-f]+)"`).FindStringSubmatch(b.shows("/einstellungen/buchregeln?nummer=0", "de"))[1]
	b.send("/einstellungen/buchregeln", http.StatusOK, "nummer", "0", "name", "A", "stand", stamp, "regeln", "paths:\n  rules:\n    - path: $title\n")
	saveDraft(t, b.server)

	data, err := os.ReadFile(b.path)
	if err != nil || !strings.Contains(string(data), "# both alike") {
		t.Fatalf("%s %v", data, err)
	}
	for number, want := range []string{"$title", "$author/$title"} {
		rules, err := settings.BookRules(data, number)
		if err != nil || rules.Paths.Rules[0].Path != want {
			t.Errorf("library %d: %v %v\n%s", number, rules.Paths.Rules, err, data)
		}
	}
}

// A short text whose aliases spell out to megabytes never gets into the draft.
func TestSetupBookRulesAliases(t *testing.T) {
	b := newSetupBench(t, folderLines+shelfLines)
	stamp := regexp.MustCompile(`name="stand" value="([0-9a-f]+)"`).FindStringSubmatch(b.shows("/einstellungen/buchregeln?nummer=0", "de"))[1]
	big := "paths:\n  rules: [{path: $author/$title}]\n  replace:\n    - {find: x, put: &p " + strings.Repeat("y", 5000) + "}\n" + strings.Repeat("    - {find: x, put: *p}\n", 400)
	body := b.send("/einstellungen/buchregeln", http.StatusBadRequest, "nummer", "0", "name", "Bücher", "stand", stamp, "regeln", big)
	if !strings.Contains(body, settings.ErrAliases.Error()) {
		t.Error("it is not said")
	}
}

// Rules shared by an anchor are not taken apart: the page says where they are.
func TestSetupBookRulesShared(t *testing.T) {
	b := newSetupBench(t, folderLines+`libraries:
  - { name: A, kind: audiobook, library: /b/a, trash: /b/ta, paths: &r { rules: [{ path: $author/$title }] } }
  - { name: B, kind: audiobook, library: /b/b, trash: /b/tb, paths: *r }
`)
	if body := b.shows("/einstellungen/buchregeln?nummer=1", "de", "kontor.yaml", "Anker"); strings.Contains(body, "<textarea") {
		t.Error("offers a form")
	}
}

// Sent for a library that is gone, rules never land in the one that has its
// number now, not with a second click either.
func TestSetupBookRulesMoved(t *testing.T) {
	rules := "paths: { rules: [{ path: $author/$title }] } }\n"
	b := newSetupBench(t, folderLines+"libraries:\n  - { name: A, kind: audiobook, library: /b/a, trash: /b/ta, "+rules+"  - { name: B, kind: audiobook, library: /b/b, trash: /b/tb, "+rules)
	stampOf := regexp.MustCompile(`name="stand" value="([0-9a-f]+)"`)
	stamp := stampOf.FindStringSubmatch(b.shows("/einstellungen/buchregeln?nummer=0", "de"))[1]
	b.send("/einstellungen/bibliothek-entfernen", http.StatusOK, "nummer", "0", "name", "A")
	body := b.send("/einstellungen/buchregeln", http.StatusConflict, "nummer", "0", "name", "A", "stand", stamp, "regeln", "paths: {rules: [{path: $title/$title}]}")
	if !strings.Contains(body, `name="name" value="A"`) {
		t.Error("the form is for the other library now")
	}
}

// Comments alone cannot be taken into the draft; that is said.
func TestSetupOnlyComments(t *testing.T) {
	b := newSetupBench(t, folderLines+shelfLines)
	stampOf := regexp.MustCompile(`name="stand" value="([0-9a-f]+)"`)
	stamp := stampOf.FindStringSubmatch(b.shows("/einstellungen/buchregeln?nummer=0", "de"))[1]
	body := b.send("/einstellungen/buchregeln", http.StatusBadRequest, "nummer", "0", "name", "Bücher", "stand", stamp, "regeln", "paths:\n  # mine\n  rules:\n    - path: $author/$title\n")
	if !strings.Contains(body, "nur in Kommentaren") || !strings.Contains(body, "# mine") {
		t.Error("it is not said")
	}
}
