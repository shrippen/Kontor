package web_test

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/inbox"
	"kontor/internal/services/library"
	"kontor/internal/services/prepare"
	"kontor/internal/testkit"
)

const (
	previewForm = `action="/eingang/vorschau"`
	storeForm   = `action="/eingang/einlagern"`
	// pageWait is how long a test waits for the background run to show on the page;
	// 5 s failed on a busy machine.
	pageWait = 30 * time.Second
)

// changeField finds the number of the preview in the page's store form.
var changeField = regexp.MustCompile(`name="change" value="(\d+)"`)

// watching runs Watch in mode AlsoImport until the test ends, once it takes asks.
func watching(t *testing.T, in *inbox.Service) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	served := make(chan struct{})
	go func() { queues[in].Serve(ctx); close(served) }()
	go func() { in.Watch(ctx, inbox.AlsoImport); close(done) }()
	t.Cleanup(func() { cancel(); <-done; <-served })
	for deadline := time.Now().Add(writesWait); !in.Writes(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for Watch to take asks")
		}
	}
}

// pageHas polls the inbox page until it holds want, and returns its body.
func pageHas(t *testing.T, server *httptest.Server, want string) string {
	t.Helper()
	var body string
	for deadline := time.Now().Add(pageWait); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if _, body = get(t, server, "/eingang", "de"); strings.Contains(body, want) {
			return body
		}
	}
	t.Fatalf("timed out waiting for %q on the page:\n%s", want, body)
	return ""
}

// Each folder without an import or a problem gets a form for the preview:
// a choice of its releases, best first, and a field for another ID or
// address; from bootleg only the button. A folder with a problem keeps its
// form, so another ID can be tried. None with the read-only switch on.
func TestInboxPreviewForm(t *testing.T) {
	d := testkit.Database(t)
	matches := repos.NewMatches(d)
	for _, f := range []model.Found{
		{Folder: "preview/Sea", Candidates: []model.Candidate{{ReleaseID: "rel-1", Title: "Sea", Artist: "Bo", Year: 2001, Format: "CD", Match: 97.5}, {ReleaseID: "rel-2", Title: "Sea (Live)", Artist: "Bo", Match: 60}}},
		{Folder: "preview/Cy", Problem: model.FolderProblem{Kind: model.ProblemOther, Text: "no audio files"}},
		{Folder: "bootleg/Live"},
	} {
		if err := matches.Set(f); err != nil {
			t.Fatal(err)
		}
	}
	folders := testkit.Folders(t)
	for _, album := range []string{"preview/Sea", "preview/Cy", "bootleg/Live"} {
		testkit.Album(t, folders, album, ".flac", 2)
	}
	server, in := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)

	_, body := get(t, server, "/eingang", "de")
	if strings.Contains(body, previewForm) || strings.Contains(body, storeForm) {
		t.Errorf("a form while the read-only switch is on:\n%s", body)
	}

	watching(t, in)
	_, body = get(t, server, "/eingang", "de")
	for _, want := range []string{`name="folder" value="preview/Sea"`, `name="folder" value="bootleg/Live"`, `<option value="rel-1">Sea – Bo (2001) · CD · 97 %</option>`, `<option value="rel-2">Sea (Live) – Bo · 60 %</option>`, ">Vorschau erstellen<", `name="other"`} {
		if !strings.Contains(body, want) {
			t.Errorf("%q missing:\n%s", want, body)
		}
	}
	if n := strings.Count(body, previewForm); n != 3 {
		t.Errorf("%d forms, want 3 (preview/Sea, preview/Cy with its problem, bootleg/Live):\n%s", n, body)
	}
	// One select for the release of a folder, one for the lane of the form
	// of many, one for that of the upload.
	if strings.Count(body, "<select") != 3 || strings.Count(body, `name="other"`) != 2 {
		t.Errorf("bootleg offers a choice or a field:\n%s", body)
	}
	if strings.Contains(body, storeForm) {
		t.Errorf("a store button before any preview:\n%s", body)
	}
}

// A release the folder lacks tracks of shows how many, in both languages.
func TestInboxLackingChoice(t *testing.T) {
	d := testkit.Database(t)
	found := model.Found{Folder: "preview/Sea", Candidates: []model.Candidate{{ReleaseID: "rel-1", Title: "Sea", Artist: "Bo", Match: 97.5, Missing: 2}, {ReleaseID: "rel-2", Title: "Sea (Live)", Artist: "Bo", Match: 60}}}
	if err := repos.NewMatches(d).Set(found); err != nil {
		t.Fatal(err)
	}
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "preview/Sea", ".flac", 2)
	server, in := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)
	watching(t, in)

	for lang, want := range map[string]string{
		"de": `<option value="rel-1">Sea – Bo · 97 % · fehlende Titel: 2</option>`,
		"en": `<option value="rel-1">Sea – Bo · 97 % · missing tracks: 2</option>`,
	} {
		_, body := get(t, server, "/eingang", lang)
		if !strings.Contains(body, want) {
			t.Errorf("%s: %q missing:\n%s", lang, want, body)
		}
		if !strings.Contains(body, `<option value="rel-2">Sea (Live) – Bo · 60 %</option>`) {
			t.Errorf("%s: a complete release shows a gap:\n%s", lang, body)
		}
	}
}

// Two releases that would read the same in the list tell what sets them apart.
func TestInboxTwinChoices(t *testing.T) {
	d := testkit.Database(t)
	same := model.Candidate{Title: "Sea", Artist: "Bo", Match: 100, Label: "Ahoy"}
	german, japanese, live := same, same, same
	german.ReleaseID, german.Country, german.CatalogNumber = "rel-1", "DE", "A 1"
	japanese.ReleaseID, japanese.Country = "rel-2", "JP"
	live.ReleaseID, live.Title, live.Country = "rel-3", "Sea (Live)", "DE"
	found := model.Found{Folder: "preview/Sea", Candidates: []model.Candidate{german, japanese, live}}
	if err := repos.NewMatches(d).Set(found); err != nil {
		t.Fatal(err)
	}
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "preview/Sea", ".flac", 2)
	server, in := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)
	watching(t, in)

	_, body := get(t, server, "/eingang", "de")
	for _, want := range []string{
		`<option value="rel-1">Sea – Bo · 100 % · DE · A 1</option>`,
		`<option value="rel-2">Sea – Bo · 100 % · JP</option>`,
		`<option value="rel-3">Sea (Live) – Bo · 100 %</option>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("%q missing:\n%s", want, body)
		}
	}
}

// An album in prepare shows when it is searched again, or that it was found;
// the owner can have it searched now (W-01, W-03).
func TestInboxWaiting(t *testing.T) {
	d := testkit.Database(t)
	at := time.Date(2026, 12, 1, 12, 0, 0, 0, time.Local)
	ahead := time.Date(2099, 12, 1, 12, 0, 0, 0, time.Local)
	for _, f := range []model.Found{
		{Folder: "prepare/Fog", Searched: ahead, Tries: 2},
		// Its time has passed, as after a restart: no date of the past.
		{Folder: "prepare/Old", Searched: at, Tries: 2},
		{Folder: "prepare/Sea", Searched: at, Tries: 1, Candidates: []model.Candidate{{ReleaseID: "r", Title: "Sea", Artist: "Bo", Match: 99}}},
		{Folder: "auto/Sky", Searched: at, Tries: 1},
	} {
		if err := repos.NewMatches(d).Set(f); err != nil {
			t.Fatal(err)
		}
	}
	folders := testkit.Folders(t)
	// On disk too, or the first pass forgets the rows; just written, so it
	// searches none.
	for _, folder := range []string{"prepare/Fog", "prepare/Old", "prepare/Sea", "auto/Sky"} {
		testkit.Album(t, folders, folder, ".flac", 1)
	}
	server, in := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)
	watching(t, in)
	_, body := get(t, server, "/eingang", "de")
	if strings.Count(body, "Nächste Suche: ") != 2 || !strings.Contains(body, "Nächste Suche: 04.12.2099 12:00") || !strings.Contains(body, "Nächste Suche: gleich") {
		t.Errorf("not the next searches, on 04.12. and soon:\n%s", body)
	}
	if !strings.Contains(body, "bereit für die Vorschau: <code>prepare/Sea</code></p>") {
		t.Errorf("the hit is not told:\n%s", body)
	}
	if code, to := postLocation(t, server, "/eingang/suchen-alle", url.Values{"pick": {"0:prepare/Fog", "0:prepare/None"}}); code != http.StatusSeeOther || to != "/eingang?angenommen=1&uebersprungen=1" {
		t.Errorf("search now: %d %q", code, to)
	}
}

// The page an album comes from is kept and shown as a link (W-02).
func TestInboxSource(t *testing.T) {
	const page = "https://ann.bandcamp.com/album/fog?a=1&b=2"
	d := testkit.Database(t)
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "prepare/Fog", ".flac", 1)
	if err := repos.NewMatches(d).Set(model.Found{Folder: "prepare/Fog", Searched: time.Now(), Tries: 1}); err != nil {
		t.Fatal(err)
	}
	server, in := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)
	if _, body := get(t, server, "/eingang", "de"); strings.Contains(body, `action="/eingang/quelle"`) {
		t.Error("a form for the source while the read-only switch is on")
	}

	watching(t, in)
	for address, want := range map[string]int{"javascript:alert(1)": http.StatusBadRequest, page: http.StatusSeeOther} {
		if code, _ := postLocation(t, server, "/eingang/quelle", url.Values{"folder": {"prepare/Fog"}, "source": {address}}); code != want {
			t.Errorf("%s: %d, want %d", address, code, want)
		}
	}
	_, body := get(t, server, "/eingang", "de")
	for _, want := range []string{"<summary>Quelle: ann.bandcamp.com</summary>", `href="https://ann.bandcamp.com/album/fog?a=1&amp;b=2" target="_blank" rel="noopener noreferrer"`} {
		if !strings.Contains(body, want) {
			t.Errorf("%q missing:\n%s", want, body)
		}
	}
}

// A damaged file is named with what is wrong, in both languages (E-13).
func TestInboxDamaged(t *testing.T) {
	d := testkit.Database(t)
	found := model.Found{Folder: "auto/Sea", Damaged: []model.Damaged{{File: "CD1/01.flac", What: model.Cut}, {File: "CD1/02.flac", What: model.Holed}, {File: "CD1/03.flac", What: model.Alien}}}
	if err := repos.NewMatches(d).Set(found); err != nil {
		t.Fatal(err)
	}
	folders := testkit.Folders(t)
	server, _ := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)
	for lang, want := range map[string]string{"de": "Beschädigte Dateien: 3", "en": "Damaged files: 3"} {
		_, body := get(t, server, "/eingang", lang)
		if !strings.Contains(body, want) || !strings.Contains(body, "<code>CD1/02.flac</code>: ") || strings.Contains(body, "inbox.damaged") {
			t.Errorf("%s: no %q, or a text missing:\n%s", lang, want, body)
		}
	}
}

// searchedNow says each stored search was made now: the tests search on a
// clock ahead, which would make every preview older than its search.
func searchedNow(t *testing.T, d *sql.DB) {
	t.Helper()
	matches := repos.NewMatches(d)
	all, err := matches.All()
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range all {
		f.Searched = time.Now()
		if err := matches.Set(f); err != nil {
			t.Fatal(err)
		}
	}
}

// sungLyrics knows the lyrics of the first song of a test album only, a sure
// text of it.
type sungLyrics struct{}

func (l sungLyrics) songs() prepare.Songs { return l }

func (sungLyrics) Each(_ context.Context, q model.LyricQuery, see func(model.Lyric) bool) error {
	if q.Title == "old title 1" {
		see(model.Lyric{Source: model.SourceLRCLIB, Text: "la la", Album: q.Album, Length: q.Length})
	}
	return nil
}

// inboxWith serves two bootleg albums, searched, and returns the pages and
// the inbox.
func inboxWith(t *testing.T) (*httptest.Server, *inbox.Service) {
	t.Helper()
	d := testkit.Database(t)
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "bootleg/Live", ".flac", 2)
	testkit.Album(t, folders, "bootleg/Many", ".flac", 5)
	server, in := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, sungLyrics{}.songs)

	// The search stores what the folder holds; the clock says it is quiet.
	if err := in.Pass(context.Background(), time.Now().Add(2*neverQuiet), inbox.OnlySearch); err != nil {
		t.Fatal(err)
	}
	searchedNow(t, d)
	return server, in
}

// Preview and store are refused while the read-only switch is on, from
// another site, and for a folder or a release that cannot be.
func TestInboxRefusals(t *testing.T) {
	server, in := inboxWith(t)
	form := url.Values{"folder": {"bootleg/Live"}}

	if got := post(t, server, "/eingang/vorschau", form, "same-origin"); got != http.StatusConflict {
		t.Errorf("preview with the read-only switch on: %d, want 409", got)
	}
	if got := post(t, server, "/eingang/einlagern", url.Values{"folder": {"bootleg/Live"}, "change": {"1"}}, "same-origin"); got != http.StatusConflict {
		t.Errorf("store with the read-only switch on: %d, want 409", got)
	}

	watching(t, in)
	if got := post(t, server, "/eingang/vorschau", form, "cross-site"); got != http.StatusForbidden {
		t.Errorf("form from another site: %d, want 403", got)
	}
	if got := post(t, server, "/eingang/vorschau", url.Values{"folder": {"bootleg/Nope"}}, "same-origin"); got != http.StatusBadRequest {
		t.Errorf("unknown folder: %d, want 400", got)
	}
	for _, other := range []string{"nonsense", "11111111-2222-3333-4444-555555555555"} {
		if got := post(t, server, "/eingang/vorschau", url.Values{"folder": {"bootleg/Live"}, "other": {other}}, "same-origin"); got != http.StatusBadRequest {
			t.Errorf("bootleg with the release %q: %d, want 400", other, got)
		}
	}
}

// The preview form queues the plan; the page then says which album it is
// for, lists the changes (folded from many files) and offers the plan.
func TestInboxPlanShown(t *testing.T) {
	server, in := inboxWith(t)
	watching(t, in)

	if got := post(t, server, "/eingang/vorschau", url.Values{"folder": {"bootleg/Live"}}, "same-origin"); got != http.StatusSeeOther {
		t.Fatalf("preview: %d, want 303", got)
	}
	body := pageHas(t, server, storeForm)
	for _, want := range []string{"<details", "RELEASESTATUS", ">neu<", "bootleg", "track 1.flac", ">Einlagern<", `neu: <code class="diff path-move">`, ".lrc</ins></code>", "Vorschau für: old album – Old Artist", `<details class="fold" data-plan>`, "2 Titel, Tags und Dateinamen ansehen", "Dateien aus dem Eingang auf dem Server kommen in Kontors Papierkorb."} {
		if !strings.Contains(body, want) {
			t.Errorf("%q missing from the plan:\n%s", want, body)
		}
	}

	if got := post(t, server, "/eingang/vorschau", url.Values{"folder": {"bootleg/Many"}}, "same-origin"); got != http.StatusSeeOther {
		t.Fatalf("preview of many: %d, want 303", got)
	}
	if body := pageHas(t, server, "5 Titel, Tags"); !strings.Contains(body, `<details class="fold" data-plan><summary>5 Titel, Tags`) {
		t.Errorf("a plan of five tracks is not folded:\n%s", body)
	}
}

// The store button queues the import of exactly the plan shown; another
// number or another site is refused.
func TestInboxStore(t *testing.T) {
	server, in := inboxWith(t)
	watching(t, in)
	if got := post(t, server, "/eingang/vorschau", url.Values{"folder": {"bootleg/Live"}}, "same-origin"); got != http.StatusSeeOther {
		t.Fatalf("preview: %d, want 303", got)
	}
	found := changeField.FindStringSubmatch(pageHas(t, server, storeForm))
	if found == nil {
		t.Fatal("no change number in the store form")
	}

	store := func(site, number string) int {
		return post(t, server, "/eingang/einlagern", url.Values{"folder": {"bootleg/Live"}, "change": {number}}, site)
	}
	if got := store("cross-site", found[1]); got != http.StatusForbidden {
		t.Errorf("store from another site: %d, want 403", got)
	}
	for _, number := range []string{"0", "x", ""} {
		if got := store("same-origin", number); got == http.StatusSeeOther {
			t.Errorf("store of change %q: %d, want a refusal", number, got)
		}
	}
	if got := store("same-origin", found[1]+"0"); got != http.StatusConflict {
		t.Errorf("store of another change: %d, want 409", got)
	}
	if got := store("same-origin", found[1]); got != http.StatusSeeOther {
		t.Fatalf("store: %d, want 303", got)
	}

	// The background run takes the ask: the folder leaves the inbox.
	waitGone(t, server, ":bootleg/Live\"")
}

// A step that drops the pictures embedded in its copy says so in the plan,
// in the language of the page (E-18).
func TestInboxImagesShown(t *testing.T) {
	d := testkit.Database(t)
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "bootleg/Live", ".flac", 1)
	server, in := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)
	if err := in.Pass(context.Background(), time.Now().Add(2*neverQuiet), inbox.OnlySearch); err != nil {
		t.Fatal(err)
	}
	searchedNow(t, d)
	watching(t, in)

	_, err := repos.NewChanges(d).Add(model.Change{
		Kind: model.ChangeImport, Origin: model.OriginOwner, Title: "Live", Folder: "A/Live", State: model.StatePlanned,
		Steps: []model.Step{
			{Kind: model.StepCopy, From: model.Place{Root: model.RootInbox, Rel: "bootleg/Live/track 1.flac"},
				To: model.Place{Root: model.RootLibrary, Rel: "A/Live/01.flac"}, Images: model.ImagesDrop},
			{Kind: model.StepCopy, From: model.Place{Root: model.RootInbox, Rel: "bootleg/Live/cover.jpg"},
				To: model.Place{Root: model.RootLibrary, Rel: "A/Live/cover.jpg"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	for lang, want := range map[string]string{"de": "eingebettete Bilder", "en": "embedded pictures"} {
		_, body := get(t, server, "/eingang", lang)
		// The sentence above the button names them too.
		body = regexp.MustCompile(`<p class="sub">(Entfernt werden|Will be removed):[^<]*</p>`).ReplaceAllString(body, "")
		if got := strings.Count(body, want); got != 1 {
			t.Errorf("%s: %q appears %d times, want once (the cover file keeps its own):\n%s", lang, want, got, body)
		}
	}

	// A newer plan writes a cover out of tracks that keep their pictures.
	cover := model.Place{Root: model.RootLibrary, Rel: "A/Live/cover.png"}
	_, err = repos.NewChanges(d).Add(model.Change{
		Kind: model.ChangeImport, Origin: model.OriginOwner, Title: "Live", Folder: "A/Live", State: model.StatePlanned,
		Steps: []model.Step{
			{Kind: model.StepCopy, From: model.Place{Root: model.RootInbox, Rel: "bootleg/Live/track 1.flac"},
				To: model.Place{Root: model.RootLibrary, Rel: "A/Live/01.flac"}},
			{Kind: model.StepWrite, From: cover, To: cover, Content: "\x89PNG\x00\xff"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	for lang, want := range map[string]string{"de": "eingebettete Bilder bleiben", "en": "embedded pictures stay"} {
		if _, body := get(t, server, "/eingang", lang); !strings.Contains(body, want) || !strings.Contains(body, "cover.png") {
			t.Errorf("%s: %q missing:\n%s", lang, want, body)
		}
	}
}
