package web_test

import (
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"kontor/internal/i18n"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/inbox"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// wordy is a preview of one folder whose files get many tags, as one from
// MusicBrainz does.
func wordy(t *testing.T) *httptest.Server {
	t.Helper()
	server, d := bootlegWorld(t)
	tags := model.Tags{model.TagTrackPeak: {"0.9"}, model.TagTrackGain: {"-7 dB"}, model.TagAlbumGain: {"-7 dB"}, model.TagAlbumPeak: {"0.9"},
		model.TagReleaseID: {"11111111"}, model.TagTitle: {"New"}, model.TagAlbum: {"Live"}, model.TagAlbumArtist: {"Bo"},
		model.TagArtist: {"Bo"}, model.TagDate: {"2001"}, model.TagLabel: {"Sea"}, model.TagReleaseCountry: {"JP"},
		"CATALOGNUMBER": {"S-1"}, "BARCODE": {"4"}, model.TagMedia: {"CD"}}
	var steps []model.Step
	for i := 1; i <= 4; i++ {
		steps = append(steps, model.Step{Kind: model.StepCopy, After: tags,
			From: model.Place{Root: model.RootInbox, Rel: fmt.Sprintf("bootleg/Live/track %d.flac", i)},
			To:   model.Place{Root: model.RootLibrary, Rel: fmt.Sprintf("Bo/Live/%02d.flac", i)}})
	}
	for _, copied := range steps {
		steps = append(steps, model.Step{Kind: model.StepMove, From: copied.From, To: model.Place{Root: model.RootTrash, Rel: copied.From.Rel}})
	}
	_, err := repos.NewChanges(d).Add(model.Change{Kind: model.ChangeImport, Origin: model.OriginOwner, Title: "Live",
		Folder: "Bo/Live", State: model.StatePlanned, Steps: steps, Created: time.Now().Add(time.Second)})
	if err != nil {
		t.Fatal(err)
	}
	return server
}

// bootlegWorld serves one searched folder whose preview can be stored.
func bootlegWorld(t *testing.T) (*httptest.Server, *sql.DB) {
	t.Helper()
	d, folders := testkit.Database(t), testkit.Folders(t)
	testkit.Album(t, folders, "bootleg/Live", ".flac", 4)
	server, in := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)
	if err := in.Pass(t.Context(), time.Now().Add(2*neverQuiet), inbox.OnlySearch); err != nil {
		t.Fatal(err)
	}
	searchedNow(t, d)
	watching(t, in)
	return server, d
}

// The button that stores, and what speaks against it, stand above the files
// and tags, which are folded (Q1-02).
func TestInboxStoreInSight(t *testing.T) {
	demand(t)
	b := signedIn(t, wordy(t), "/eingang")
	const row = `document.querySelector('[data-row="bootleg/Live"]')`
	const store = row + `?.querySelector('form[action="/eingang/einlagern"] button')`

	for _, size := range [][2]int{{1280, 800}, {390, 844}} {
		b.window(size[0], size[1])
		b.wait(store + ` && document.readyState === "complete"`) // measured with its styles
		b.eval(row + `.querySelector("details.actions").open = true`)
		if below, _ := b.eval(store + `.getBoundingClientRect().bottom - ` + row + `.getBoundingClientRect().top`).(float64); below <= 0 || below > float64(size[1]) {
			t.Errorf("%d×%d: the button ends %v px below the head of the row", size[0], size[1], below)
		}
		if n := b.eval(row + `.querySelectorAll(".btn-accent").length`); n != 1.0 {
			t.Errorf("%d×%d: %v main buttons", size[0], size[1], n)
		}
		if open := b.eval(row + `.querySelector("details[data-plan]").open`); open != false {
			t.Errorf("%d×%d: the files are unfolded", size[0], size[1])
		}
	}
	b.noErrors()
}

// The tags of a preview are named for people, the name of the file format
// behind (Q1-06), and the fold says what is in it.
func TestInboxPlanWords(t *testing.T) {
	server := wordy(t)
	for lang, want := range map[string][]string{
		"de": {"4 Titel, Tags und Dateinamen ansehen", "Spitzenpegel des Titels <code>REPLAYGAIN_TRACK_PEAK</code>", "Kontors Papierkorb", "Auf deinem Gerät bleibt alles", "Kommt nach: <code>Bo/Live</code>"},
		"en": {"Show 4 tracks, their tags and file names", "Peak of the track <code>REPLAYGAIN_TRACK_PEAK</code>", "Kontor’s trash", "Nothing changes on your device", "Goes to: <code>Bo/Live</code>"},
	} {
		_, page := get(t, server, "/eingang", lang)
		for _, text := range want {
			if !strings.Contains(page, text) {
				t.Errorf("%s: %q missing:\n%s", lang, text, page)
			}
		}
	}
}

// Without a preview, making one is the main step; which release comes first
// only where that is open (Q1-04).
func TestInboxPreviewFirst(t *testing.T) {
	d, folders := testkit.Database(t), testkit.Folders(t)
	matches := repos.NewMatches(d)
	for folder, match := range map[string]float64{"preview/Sure": 99, "preview/Open": 60} {
		testkit.Album(t, folders, folder, ".flac", 1)
		found := model.Found{Folder: folder, Candidates: []model.Candidate{{ReleaseID: "r", Title: "Sea", Artist: "Bo", Match: match}, {ReleaseID: "s", Title: "Sea", Artist: "Bo", Match: 50}}}
		if err := matches.Set(found); err != nil {
			t.Fatal(err)
		}
	}
	server, in := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)
	watching(t, in)

	_, page := get(t, server, "/eingang", "de")
	const button = `<button class="btn btn-accent btn-sm" data-preview>Vorschau erstellen</button>`
	const after = "Danach siehst du, was sich ändert, und kannst einlagern."
	for folder, first := range map[string]bool{"preview/Sure": true, "preview/Open": false} {
		row := rowOf(t, page, folder)
		at, choice := strings.Index(row, button), strings.Index(row, `name="release"`)
		if at < 0 || !strings.Contains(row, after) || (at < choice) != first {
			t.Errorf("%s: button at %d, choice at %d:\n%s", folder, at, choice, row)
		}
	}
}

// rowOf is the row of a folder of the music.
func rowOf(t *testing.T, page, folder string) string {
	t.Helper()
	_, row, found := strings.Cut(page, `data-row="`+folder+`"`)
	if !found {
		t.Fatalf("no row of %s:\n%s", folder, page)
	}
	row, _, _ = strings.Cut(row, `data-row="`)
	return row
}

// The lanes are named for people, with their folder (Q1-06).
func TestInboxWords(t *testing.T) {
	server, in := inboxWith(t)
	watching(t, in)

	for lang, want := range map[string][]string{
		"de": {`<option value="preview">Mit Vorschau (preview)</option>`, `<option value="auto">Von selbst (auto)</option>`, `<option value="prepare">Nochmal suchen (prepare)</option>`, `<option value="bootleg">Bootlegs (bootleg)</option>`, "Die Vorgabe passt meist"},
		"en": {`<option value="preview">With preview (preview)</option>`, `<option value="auto">By itself (auto)</option>`, "The default usually fits"},
	} {
		_, page := get(t, server, "/eingang", lang)
		for _, text := range want {
			if !strings.Contains(page, text) {
				t.Errorf("%s: %q missing:\n%s", lang, text, page)
			}
		}
		_, upload, _ := strings.Cut(page, "data-upload ")
		upload, _, _ = strings.Cut(upload, "</form>")
		if strings.Contains(upload, "quiet_for") {
			t.Errorf("%s: a setting in the upload form:\n%s", lang, upload)
		}
	}
}

// A row says since when its folder waits, and the newest come first; the parts
// of a box stay together, in their order (Q1-09).
func TestInboxNewestFirst(t *testing.T) {
	a := newArrivals(t)
	matches := repos.NewMatches(a.db)
	now := time.Now()
	for folder, age := range map[string]int{"preview/Old": 9, "preview/Box CD1": 8, "preview/Mid": 3, "preview/Box CD2": 1, "preview/New": 0} {
		testkit.Album(t, a.music, folder, ".flac", 1)
		if err := matches.Set(model.Found{Folder: folder, Changed: now.AddDate(0, 0, -age)}); err != nil {
			t.Fatal(err)
		}
	}
	a.serve(t)

	_, page := get(t, a.server, "/eingang?art=musik", "de")
	var order []string
	for _, row := range regexp.MustCompile(`data-row="preview/([^"]*)"`).FindAllStringSubmatch(page, -1) {
		order = append(order, row[1])
	}
	if got, want := strings.Join(order, ", "), "New, Box CD1, Box CD2, Mid, Old"; got != want {
		t.Errorf("order %q, want %q", got, want)
	}
	for _, want := range []string{"seit heute " + now.Format("15:04") + "</time>", "seit 3 Tagen</time>", `<time datetime="` + now.Format(time.RFC3339) + `"`} {
		if !strings.Contains(page, want) {
			t.Errorf("%q missing:\n%s", want, page)
		}
	}
	// A book waits since its files came, its audio files too.
	book, err := a.books.Arrival(fogArrival)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range book.Files {
		if f.Touched.IsZero() {
			t.Errorf("%s of the book has no time", f.Name)
		}
	}
}

// Taking back says what happens to files changed since (Q1-10).
func TestUndoAskWords(t *testing.T) {
	for lang, want := range map[string]string{
		"de": "Hast du die Dateien seitdem geändert, lehnt Kontor ab und lässt alles, wie es ist.",
		"en": "If you changed the files since, Kontor refuses and leaves everything as it is.",
	} {
		if got := i18n.T(i18n.Lang(lang), "history.ask.undo"); got != want {
			t.Errorf("%s: %q", lang, got)
		}
	}
}

// openWorld serves one sure album and one with three releases, none sure.
func openWorld(t *testing.T) *httptest.Server {
	t.Helper()
	server, in, _ := openInbox(t)
	watching(t, in)
	return server
}

// openInbox is openWorld while the read-only switch is still on.
func openInbox(t *testing.T) (*httptest.Server, *inbox.Service, *sql.DB) {
	t.Helper()
	d, folders := testkit.Database(t), testkit.Folders(t)
	matches := repos.NewMatches(d)
	other := model.Candidate{ReleaseID: "s", Title: "Sea", Artist: "Bo", Match: 50}
	for folder, list := range map[string][]model.Candidate{
		"preview/Sure": {{ReleaseID: "r", Title: "Sea", Artist: "Bo", Match: 99}, other},
		"preview/Open": {{ReleaseID: "r", Title: "Sea", Artist: "Bo", Match: 60}, other, other},
	} {
		testkit.Album(t, folders, folder, ".flac", 1)
		if err := matches.Set(model.Found{Folder: folder, Candidates: list}); err != nil {
			t.Fatal(err)
		}
	}
	server, in := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)
	return server, in, d
}

// The number of other releases says what it counts.
func TestInboxOtherReleases(t *testing.T) {
	server := openWorld(t)
	for lang, want := range map[string][]string{
		"de": {"1 andere Ausgabe steht zur Wahl.", "2 andere Ausgaben stehen zur Wahl."},
		"en": {"1 other release to choose from.", "2 other releases to choose from."},
	} {
		_, page := get(t, server, "/eingang", lang)
		for _, text := range want {
			if !strings.Contains(page, text) {
				t.Errorf("%s: %q missing:\n%s", lang, text, page)
			}
		}
	}
}

// The further actions of a folder share a row that wraps, from the left edge of
// the rest.
func TestInboxActionsRow(t *testing.T) {
	demand(t)
	b := signedIn(t, openWorld(t), "/eingang")
	const row = `document.querySelector('[data-row="preview/Sure"]')`
	const acts = `[...` + row + `.querySelectorAll('[formaction="/eingang/zuordnen"], [data-load], form[action="/eingang/eintragen"] button')]`
	b.wait(acts + `.length === 3`)
	b.eval(row + `.querySelector("details.actions").open = true`)
	b.wait(acts + `.every((a) => !a.hidden)`)
	edge := row + `.querySelector("[data-preview]").getBoundingClientRect().left`

	for _, size := range [][2]int{{1280, 800}, {390, 844}} {
		b.window(size[0], size[1])
		tops, _ := b.eval(`new Set(` + acts + `.map((a) => Math.round(a.getBoundingClientRect().top))).size`).(float64)
		if most := map[int]float64{1280: 1, 390: 2}[size[0]]; tops > most {
			t.Errorf("%d px: %v lines of actions", size[0], tops)
		}
		if off, _ := b.eval(acts + `[0].getBoundingClientRect().left - ` + edge).(float64); off != 0 {
			t.Errorf("%d px: the actions start %v px off", size[0], off)
		}
	}
	b.noErrors()
}

// Where there is nothing to choose, no other release is told of.
func TestInboxNoChoiceNoCount(t *testing.T) {
	server, _, _ := openInbox(t)
	if _, page := get(t, server, "/eingang", "de"); strings.Contains(page, "zur Wahl.") {
		t.Errorf("a choice while nothing can be asked:\n%s", page)
	}
}

// planned stores a preview of a folder.
func planPreview(t *testing.T, d *sql.DB, c model.Change) {
	t.Helper()
	c.Kind, c.Origin, c.State, c.Created = model.ChangeImport, model.OriginOwner, model.StatePlanned, time.Now().Add(time.Second)
	// The originals go to the trash, as with any import.
	for _, step := range c.Steps {
		c.Steps = append(c.Steps, model.Step{Kind: model.StepMove, From: step.From, To: model.Place{Root: model.RootTrash, Rel: step.From.Rel}})
	}
	if _, err := repos.NewChanges(d).Add(c); err != nil {
		t.Fatal(err)
	}
}

// copied is the step of a preview that brings one file of a folder.
func copied(folder, file string, before, after model.Tags) model.Step {
	return model.Step{Kind: model.StepCopy, Before: before, After: after,
		From: model.Place{Root: model.RootInbox, Rel: folder + "/" + file},
		To:   model.Place{Root: model.RootLibrary, Rel: "Bo/Sea/" + file}}
}

// again is the form that the first button of a row for a preview sends.
func again(t *testing.T, page, folder string) (string, url.Values) {
	t.Helper()
	for _, form := range strings.Split(rowOf(t, page, folder), "</form>") {
		if !strings.Contains(form, "data-preview") {
			continue
		}
		form = form[strings.LastIndex(form, "<form"):]
		sent := url.Values{}
		for _, m := range regexp.MustCompile(`type="hidden" name="([^"]*)" value="([^"]*)"`).FindAllStringSubmatch(form, -1) {
			sent.Set(m[1], m[2])
		}
		for _, m := range regexp.MustCompile(`<option value="([^"]*)" selected`).FindAllStringSubmatch(form, -1) {
			sent.Set("release", m[1])
		}
		return form, sent
	}
	t.Fatalf("no button for a preview of %s:\n%s", folder, page)
	return "", nil
}

// "Make the preview anew" asks for the preview that is shown: its release,
// and what it does with the album that is there.
func TestInboxPreviewAgain(t *testing.T) {
	const entered = "33333333-2222-3333-4444-555555555555"
	for name, want := range map[string]struct {
		folder, release, replaces string
		joins                     []string
	}{
		"replace": {folder: "preview/Sea", release: replaceRelease, replaces: replaceHome},
		"join":    {folder: "preview/Sea", release: replaceRelease, joins: []string{"01.flac"}},
		"entered": {folder: "preview/Fresh", release: entered},
	} {
		server, in, d, _ := replaceWorld(t)
		watching(t, in)
		tags := model.Tags{model.TagReleaseID: {want.release}, model.TagAlbum: {"Sea"}}
		c := model.Change{Title: "Sea", Folder: replaceHome, Replaces: want.replaces, Joins: want.joins, Report: took(want.release),
			Steps: []model.Step{copied(want.folder, "03.flac", nil, tags)}}
		planPreview(t, d, c)

		_, page := get(t, server, "/eingang", "de")
		form, sent := again(t, page, want.folder)
		if !strings.Contains(form, "Vorschau neu erstellen") && !strings.Contains(rowOf(t, page, want.folder), "Vorschau neu erstellen") {
			t.Errorf("%s: no button to make it anew:\n%s", name, form)
		}
		for key, value := range map[string]string{"release": want.release, "replace": want.replaces, "join": map[bool]string{true: replaceHome}[want.joins != nil]} {
			if got := sent.Get(key); got != value {
				t.Errorf("%s: sends %s=%q, want %q:\n%s", name, key, got, value, form)
			}
		}
		if got := post(t, server, "/eingang/vorschau", sent, "same-origin"); got != http.StatusOK && got != http.StatusSeeOther {
			t.Errorf("%s: asked anew: %d", name, got)
		}
	}
}

// What storing takes off the files stands above the button.
func TestInboxDropsSaid(t *testing.T) {
	server, d := bootlegWorld(t)
	before := model.Tags{"COMMENT": {"a"}, "ENCODER": {"b"}}
	after := model.Tags{"COMMENT": nil, "ENCODER": nil}
	first, second := copied("bootleg/Live", "track 1.flac", before, after), copied("bootleg/Live", "track 2.flac", before, after)
	first.Images, second.Images = model.ImagesDrop, model.ImagesDrop
	planPreview(t, d, model.Change{Title: "Sea", Folder: "Bo/Sea", Steps: []model.Step{first, second}})
	pageHas(t, server, `action="/eingang/einlagern"`) // once it is known that the library can be written

	for lang, want := range map[string]string{
		"de": "Entfernt werden: 2 Tags, eingebettete Bilder aus 2 Dateien.",
		"en": "Will be removed: 2 tags, embedded pictures from 2 files.",
	} {
		_, page := get(t, server, "/eingang", lang)
		row := rowOf(t, page, "bootleg/Live")
		at, button := strings.Index(row, want), strings.Index(row, `action="/eingang/einlagern"`)
		if at < 0 || at > button {
			t.Errorf("%s: %q at %d, button at %d:\n%s", lang, want, at, button, row)
		}
	}
}

// The sentence about the lane fits the choice the browser put back.
func TestUploadLaneRestored(t *testing.T) {
	demand(t)
	b := signedIn(t, openWorld(t), "/eingang")
	const form = `document.querySelector("[data-upload]")`
	b.wait(`document.readyState === "complete" && ` + form)
	b.eval(form + `.querySelector("[data-lane]").value = "auto"`)
	b.eval(`window.dispatchEvent(new PageTransitionEvent("pageshow"))`)
	if shown := b.eval(`[...` + form + `.querySelectorAll("[data-lane-hint]:not([hidden])")].map((e) => e.dataset.laneHint).join()`); shown != "auto" {
		t.Errorf("the sentence of %q shows", shown)
	}
	b.noErrors()
}

// The release of a preview is known also where the files carry its number
// already, so that no tag of it changes.
func TestInboxPreviewAgainTagged(t *testing.T) {
	server, in := bareTagged(t, model.Tags{model.TagReleaseID: {ferryRelease}})
	watching(t, in)
	if got := post(t, server, "/eingang/vorschau", url.Values{"folder": {"preview/Bare"}, "other": {ferryRelease}}, "same-origin"); got != http.StatusSeeOther {
		t.Fatal("asked:", got)
	}
	page := pageHas(t, server, `action="/eingang/einlagern"`)

	if form, sent := again(t, page, "preview/Bare"); sent.Get("release") != ferryRelease {
		t.Errorf("sends release=%q:\n%s", sent.Get("release"), form)
	}
}

// Enter previews what a digit has chosen, though the first button of the row
// would replace the album that is there.
func TestKeyEnterAfterChoice(t *testing.T) {
	demand(t)
	server, in, d, _ := replaceWorld(t)
	other := model.Candidate{ReleaseID: replaceFresh, Title: "Sea", Artist: "Bo", Match: 60}
	found := model.Found{Folder: "preview/Sea", Existing: replaceHome, Candidates: []model.Candidate{{ReleaseID: replaceRelease, Title: "Sea", Artist: "Bo", Match: 97.5}, other}}
	if err := repos.NewMatches(d).Set(found); err != nil {
		t.Fatal(err)
	}
	watching(t, in)
	planPreview(t, d, replacing())
	b := signedIn(t, server, "/eingang")
	const row = `document.querySelector('[data-row="preview/Sea"]')`
	b.wait(`document.readyState === "complete" && ` + row + `?.querySelector('input[name=replace]')`)
	b.eval(`window.addEventListener("submit", (e) => { window.sent = new URLSearchParams(new FormData(e.target)).toString(); e.preventDefault(); e.stopImmediatePropagation(); }, true)`)

	press := func(key string) {
		b.eval(row + `.focus(); ` + row + `.dispatchEvent(new KeyboardEvent("keydown", { key: "` + key + `", bubbles: true }))`)
	}
	press("2")
	press("Enter")
	sent, _ := b.eval(`window.sent`).(string)
	if !strings.Contains(sent, "release="+replaceFresh) || strings.Contains(sent, "replace=") {
		t.Errorf("Enter sends %q", sent)
	}
	b.noErrors()
}

// replacing is a preview of preview/Sea that replaces the album there.
func replacing() model.Change {
	return model.Change{Title: "Sea", Folder: replaceHome, Replaces: replaceHome, Report: took(replaceRelease),
		Steps: []model.Step{copied("preview/Sea", "03.flac", nil, model.Tags{model.TagAlbum: {"Sea"}})}}
}

// took is the report of a preview that took a release.
func took(release string) *model.ImportReport {
	return &model.ImportReport{Chosen: &model.ReportRelease{ID: release}}
}
