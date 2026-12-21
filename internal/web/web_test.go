package web_test

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.senan.xyz/taglib"

	"kontor/internal/db"
	"kontor/internal/files"
	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/paths"
	"kontor/internal/repos"
	"kontor/internal/services/auth"
	"kontor/internal/services/change"
	"kontor/internal/services/inbox"
	"kontor/internal/services/library"
	"kontor/internal/settings"
	"kontor/internal/testkit"
	"kontor/internal/web"
)

// site serves a catalogue of two albums, one with a cover and lyrics.
// writesWait is how long a test waits for Watch to take asks.
const writesWait = 5 * time.Second

func site(t *testing.T) *httptest.Server {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })

	folders := testkit.Folders(t)
	lib := folders[model.RootLibrary]
	testkit.Audio(t, filepath.Join(lib, "Ann/[1994] Fog & Sea/01.flac"), model.Tags{"ALBUM": {"Fog & Sea"}, "ALBUMARTIST": {"Ann"},
		"TITLE": {"Harbour"}, "DATE": {"1994"}, "TRACKNUMBER": {"1"}, "LYRICS": {"[00:12.00]Fog on the water"}})
	testkit.Audio(t, filepath.Join(lib, "Bo/Quiet/01.mp3"), model.Tags{"ALBUM": {"Quiet"}, "ALBUMARTIST": {"Bo"}, "LYRICS": {"[Instrumental]"}})
	cover, err := os.ReadFile("testdata/cover.png")
	if err != nil {
		t.Fatal(err)
	}
	if err := taglib.WriteImage(filepath.Join(lib, "Ann/[1994] Fog & Sea/01.flac"), cover); err != nil {
		t.Fatal(err)
	}

	service := library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t))
	if _, err := service.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	return serve(t, d, service)
}

// password is the owner's password in the tests.
const password = "harbour lights"

// serve starts the pages, with a sign-in the requests of get carry.
func serve(t *testing.T, d *sql.DB, lib *library.Service) *httptest.Server {
	t.Helper()
	server, _ := serveInbox(t, d, lib, testkit.Folders(t))
	return server
}

// serveInbox is serve on these folders, also giving the inbox the pages use.
func serveInbox(t *testing.T, d *sql.DB, lib *library.Service, folders files.Folders) (*httptest.Server, *inbox.Service) {
	t.Helper()
	signIn := auth.New(repos.NewAuth(d))
	if err := signIn.SetPassword(password); err != nil {
		t.Fatal(err)
	}
	token, err := signIn.SignIn(password)
	if err != nil {
		t.Fatal(err)
	}
	changes := change.New(repos.NewChanges(d), repos.NewMark(d), apply.New(folders, apply.Writable), folders)
	if err := changes.Adopt(); err != nil {
		t.Fatal(err)
	}
	in := inbox.New(folders, nil, changes, repos.NewMatches(d), inbox.Rules{Paths: rules(t), Sure: 95})
	server := httptest.NewServer(web.Handler(lib, in, signIn))
	t.Cleanup(server.Close)
	tokens[server] = token
	return server, in
}

// tokens holds each server's sign-in.
var tokens = map[*httptest.Server]string{}

func get(t *testing.T, server *httptest.Server, path, lang string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, server.URL+path, nil)
	req.Header.Set("Accept-Language", lang)
	req.AddCookie(&http.Cookie{Name: "kontor_session", Value: tokens[server]})
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(body)
}

func TestPages(t *testing.T) {
	server := site(t)
	album := "/album/Ann/%5B1994%5D%20Fog%20&%20Sea"
	for _, c := range []struct {
		path, lang string
		want       []string
	}{
		{"/", "de", []string{"2 Alben, 2 Titel", "1990", "ohne Jahr", "Fog &amp; Sea"}},
		{"/?farbe=words", "en", []string{"Colour by", "Synced", "Instrumental"}},
		{"/bibliothek", "de", []string{"2 Alben", "Fog &amp; Sea", "Quiet"}},
		{"/bibliothek?ansicht=liste&texte=instrumental", "de", []string{"1 Alben", "Quiet"}},
		{"/bibliothek?q=fog", "en", []string{"1 albums", "Fog &amp; Sea"}},
		{"/bibliothek?seite=100000000000000000", "de", []string{"2 Alben"}},
		{"/wartung", "de", []string{"Wartung", "Jahr fehlt oder unplausibel", "Kein Cover", "?art=cover"}},
		{"/wartung?art=year", "en", []string{"Year missing or unlikely", "Quiet", `data-label="Album"`, "cards-sm",
			`id="liste"`, `href="/wartung?art=cover#liste"`, `class="btn btn-accent btn-sm" href="/wartung?art=year#liste" aria-current="true"`}},
		{"/wartung?art=gibtsnicht", "de", []string{"Wartung"}},
		{album, "de", []string{"Harbour", "Mitlaufend"}},
		{album + "?reiter=texte", "de", []string{"0:12", "Fog on the water"}},
		{album + "?reiter=tags", "de", []string{"ALBUMARTIST", "Ann"}},
		{album + "?reiter=dateien", "de", []string{"[1994] Fog &amp; Sea/", "01.flac"}},
	} {
		code, body := get(t, server, c.path, c.lang)
		if code != http.StatusOK {
			t.Errorf("%s: %d", c.path, code)
		}
		for _, want := range c.want {
			if !strings.Contains(body, want) {
				t.Errorf("%s: no %q", c.path, want)
			}
		}
	}
}

// The sign-in page links to no page that needs a sign-in.
func TestSignInPageLinks(t *testing.T) {
	server := site(t)
	res, err := http.Get(server.URL + "/anmelden") // without the test's sign-in
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusOK || strings.Contains(string(body), `href="/bibliothek"`) || strings.Contains(string(body), `href="/"`) {
		t.Errorf("/anmelden: %d, links to pages behind the sign-in", res.StatusCode)
	}
}

// After the scan the pages show no progress, and /stand says how it ended.
func TestScanState(t *testing.T) {
	server := site(t)
	if _, body := get(t, server, "/", "de"); strings.Contains(body, "data-scan") {
		t.Error("progress shown while nothing runs")
	}
	code, body := get(t, server, "/stand", "de")
	if code != http.StatusOK || !strings.Contains(body, `"running":false`) || !strings.Contains(body, `"total":2`) {
		t.Errorf("/stand: %d %s", code, body)
	}
}

func TestMissing(t *testing.T) {
	server := site(t)
	for path, want := range map[string]int{
		"/album/Nobody/Nothing":                 http.StatusNotFound,
		"/cover/Bo/Quiet":                       http.StatusNotFound,
		"/cover/Ann/%5B1994%5D%20Fog%20&%20Sea": http.StatusOK,
		"/static/kante/shrippen.css":            http.StatusOK,
	} {
		if code, _ := get(t, server, path, ""); code != want {
			t.Errorf("%s: %d, want %d", path, code, want)
		}
	}
}

// speedAlbums is a collection as large as the owner's (6,637 albums).
const speedAlbums = 7000

// pageBudget is the most a page may take at full size (A-05).
const pageBudget = 300 * time.Millisecond

// A page of a full collection answers within the budget.
func TestSpeed(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	albums := repos.NewAlbums(d)
	entries := make([]model.Entry, 0, speedAlbums)
	for i := range speedAlbums {
		entries = append(entries, model.Entry{
			Album: model.Album{Folder: fmt.Sprintf("Artist %d/[%d] Album %d", i%900, 1960+i%66, i), Artist: fmt.Sprintf("Artist %d", i%900),
				Title: fmt.Sprintf("Album %d", i), Year: 1960 + i%66, Codec: "flac", Tracks: 8 + i%20, Lyrics: i % 12},
			Cover: &model.Cover{Color: "#336699", Thumb: []byte{1}},
		})
	}
	if err := albums.Put(entries); err != nil {
		t.Fatal(err)
	}

	server := serve(t, d, library.New(albums, repos.NewMark(d), testkit.Folders(t), rules(t)))
	for _, path := range []string{"/", "/?farbe=words", "/bibliothek", "/bibliothek?ansicht=liste&sortierung=artist", "/bibliothek?q=album%2012", "/wartung", "/wartung?art=noid"} {
		get(t, server, path, "de") // warm up
		start := time.Now()
		if code, _ := get(t, server, path, "de"); code != http.StatusOK {
			t.Errorf("%s: %d", path, code)
		}
		// Under the race detector the budget grows; CI also measures without it.
		if took, budget := time.Since(start), pageBudget*raceSlowdown; took > budget {
			t.Errorf("%s took %v, more than %v", path, took, budget)
		}
	}
}

// Without a sign-in only the sign-in page, styles and the sign of life
// answer; a wrong password lets no one in.
func TestSignIn(t *testing.T) {
	server := site(t)
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	try := func(method, path string, body url.Values, cookie string) *http.Response {
		t.Helper()
		req, _ := http.NewRequest(method, server.URL+path, strings.NewReader(body.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if cookie != "" {
			req.AddCookie(&http.Cookie{Name: "kontor_session", Value: cookie})
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res
	}

	for path, want := range map[string]int{"/": http.StatusSeeOther, "/bibliothek": http.StatusSeeOther,
		"/cover/Ann/x": http.StatusSeeOther, "/anmelden": http.StatusOK, "/healthz": http.StatusOK, "/static/kontor.css": http.StatusOK} {
		if got := try(http.MethodGet, path, nil, "").StatusCode; got != want {
			t.Errorf("%s without sign-in: %d, want %d", path, got, want)
		}
	}
	if got := try(http.MethodGet, "/", nil, "made-up").StatusCode; got != http.StatusSeeOther {
		t.Errorf("made-up token: %d", got)
	}
	if got := try(http.MethodPost, "/anmelden", url.Values{"passwort": {"wrong one!"}}, "").StatusCode; got != http.StatusUnauthorized {
		t.Errorf("wrong password: %d", got)
	}

	res := try(http.MethodPost, "/anmelden", url.Values{"passwort": {password}}, "")
	var token string
	for _, c := range res.Cookies() {
		if c.Name == "kontor_session" && c.HttpOnly {
			token = c.Value
		}
	}
	if res.StatusCode != http.StatusSeeOther || token == "" {
		t.Fatalf("sign-in: %d, token %q", res.StatusCode, token)
	}
	if got := try(http.MethodGet, "/", nil, token).StatusCode; got != http.StatusOK {
		t.Errorf("signed in: %d", got)
	}
	if res := try(http.MethodGet, "/anmelden", nil, token); res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/" {
		t.Errorf("sign-in page when signed in: %d to %q", res.StatusCode, res.Header.Get("Location"))
	}
	try(http.MethodPost, "/abmelden", nil, token)
	if got := try(http.MethodGet, "/", nil, token).StatusCode; got != http.StatusSeeOther {
		t.Errorf("after signing out: %d", got)
	}
}

// A wrong password shows its message, also to a browser that takes gzip.
func TestSignInWrong(t *testing.T) {
	server := site(t)
	req, _ := http.NewRequest(http.MethodPost, server.URL+"/anmelden", strings.NewReader("passwort=wrong+one%21"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept-Language", "en")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusUnauthorized || !strings.Contains(string(body), "The password is wrong.") {
		t.Errorf("%d %s: %.60q", res.StatusCode, res.Header.Get("Content-Type"), body)
	}
}

// Too many wrong passwords answer 429 and say when to try again.
func TestSignInThrottled(t *testing.T) {
	server := site(t)
	post := func() (int, string) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPost, server.URL+"/anmelden", strings.NewReader("passwort=wrong+one%21"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Accept-Language", "en")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(body)
	}

	for range 5 {
		post()
	}
	if code, body := post(); code != http.StatusTooManyRequests || !strings.Contains(body, "Try again later") {
		t.Errorf("throttled: %d", code)
	}
}

// rules are path rules as beets names folders.
func rules(t *testing.T) *paths.Rules {
	t.Helper()
	r, err := paths.New(settings.Paths{Rules: []settings.PathRule{{Path: "$albumartist/[$year] $album/$title"}}})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// The copies of one release share their title: the list tells them apart
// by folder and format.
func TestUpkeepTwins(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	folders := testkit.Folders(t)
	lib := folders[model.RootLibrary]
	tags := model.Tags{"ALBUM": {"Fog"}, "ALBUMARTIST": {"Ann"}, "TITLE": {"Harbour"}, "MUSICBRAINZ_ALBUMID": {"rel-1"}}
	testkit.Audio(t, filepath.Join(lib, "Ann/Fog/01.flac"), tags)
	testkit.Audio(t, filepath.Join(lib, "Ann/Fog (MP3)/01.mp3"), tags)
	testkit.Audio(t, filepath.Join(lib, "Zed/Fog/01.mp3"), tags)
	big := model.Tags{"ALBUM": {"Big"}, "ALBUMARTIST": {"Cy"}, "TITLE": {"A"}, "MUSICBRAINZ_ALBUMID": {"rel-big"}}
	testkit.Audio(t, filepath.Join(lib, "Cy/Big/CD1/01.flac"), with(big, "DISCNUMBER", "1"))
	testkit.Audio(t, filepath.Join(lib, "Cy/Big/CD2/01.flac"), with(big, "DISCNUMBER", "2"))
	half := model.Tags{"ALBUM": {"Half"}, "ALBUMARTIST": {"Cy"}, "MUSICBRAINZ_ALBUMID": {"rel-half"}, "TRACKNUMBER": {"1"}}
	testkit.Audio(t, filepath.Join(lib, "Cy/Half/CD1/01.flac"), with(half, "TITLE", "One"))
	testkit.Audio(t, filepath.Join(lib, "Cy/Half/CD2/01.flac"), with(half, "TITLE", "Two"))
	dot := model.Tags{"ALBUM": {"Dot"}, "ALBUMARTIST": {"Di"}, "MUSICBRAINZ_ALBUMID": {"rel-dot"}, "TRACKNUMBER": {"1"}, "DISCNUMBER": {"1"}}
	testkit.Audio(t, filepath.Join(lib, "Di/Dot/01.flac"), with(dot, "TITLE", "Right"))
	testkit.Audio(t, filepath.Join(lib, "Di/Dot/02.flac"), with(with(dot, "TITLE", "Next"), "TRACKNUMBER", "2"))
	testkit.Audio(t, filepath.Join(lib, "Di/Dot (other)/01.flac"), with(dot, "TITLE", "Wrong"))
	testkit.Audio(t, filepath.Join(lib, "Bo/Sea/01.flac"), model.Tags{"ALBUM": {"Sea"}, "ALBUMARTIST": {"Bo"}, "TITLE": {"A"}, "MUSICBRAINZ_ALBUMID": {"rel-2"}})
	testkit.Audio(t, filepath.Join(lib, "Bo/Sea (2)/01.flac"), model.Tags{"ALBUM": {"Sea"}, "ALBUMARTIST": {"Bo"}, "TITLE": {"A"}, "MUSICBRAINZ_ALBUMID": {"rel-2"}})
	service := library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t))
	if _, err := service.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}

	server := serve(t, d, service)
	_, body := get(t, server, "/wartung?art=twin", "de")
	for _, want := range []string{"Doppelt", "<span>Fog (MP3)</span>", `data-label="Format">mpeg`, `data-label="Format">flac`} {
		if !strings.Contains(body, want) {
			t.Errorf("no %q", want)
		}
	}
	if strings.Contains(body, "CD1") || strings.Contains(body, "Half") {
		t.Error("disc folders of one release listed as copies")
	}

	// Halves on CD1 and CD2 are no clash; another title at the same
	// place is, with the number of tracks to tell which is which.
	_, clash := get(t, server, "/wartung?art=clash", "de")
	for _, want := range []string{"Gleiche ID, andere Titel", "<span>Dot</span>", `data-label="Titel">2`} {
		if !strings.Contains(clash, want) {
			t.Errorf("clash: no %q", want)
		}
	}
	if strings.Contains(clash, "CD1") {
		t.Error("clash: halves listed")
	}

	// The copies of one release stand together: Zed/Fog follows Ann/Fog.
	sea, zed := strings.Index(body, "<span>Sea</span>"), strings.Index(body, "<span>Zed</span>")
	if sea < zed {
		t.Error("Bo/Sea between the copies of Fog")
	}
}

// with is tags with one more value.
func with(tags model.Tags, name, value string) model.Tags {
	out := maps.Clone(tags)
	out[name] = []string{value}
	return out
}

// What is left of a moved album (lyrics, a cover) shows as a folder
// without music; folders in or above an album do not.
func TestUpkeepBare(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	folders := testkit.Folders(t)
	lib := folders[model.RootLibrary]
	testkit.Audio(t, filepath.Join(lib, "Ann/Fog/01.flac"), model.Tags{"ALBUM": {"Fog"}, "ALBUMARTIST": {"Ann"}, "TITLE": {"A"}})
	// Music Kontor cannot read is no leftover: Ann/SACD and Bob are not
	// listed, Bob not even for his lyrics; nor Zed, whose hidden folder
	// may hold music.
	for _, name := range []string{"Ann/Old/01.lrc", "Ann/Old/cover.jpg", "Ann/Old/Scans/back.jpg", "Ann/Fog/Scans/front.jpg", "Ann/artist.jpg",
		"Ann/SACD/01.dsf", "Bob/Live/01.mka", "Bob/Lyrics/01.lrc", "Zed/cover.jpg", "Zed/.Hidden/01.flac"} {
		path := filepath.Join(lib, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	service := library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t))
	if _, err := service.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	// What a scan found is in the catalogue: a restart shows it at once.
	server := serve(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)))

	_, body := get(t, server, "/wartung", "de")
	if !strings.Contains(body, "Ordner ohne Musik") || !strings.Contains(body, "für 1 Alben") {
		t.Errorf("no folder without music, or it counts as an album:\n%s", body)
	}
	_, body = get(t, server, "/wartung?art=bare", "de")
	if !strings.Contains(body, "<span>Old</span>") || !strings.Contains(body, `data-label="Dateien">3<`) {
		t.Errorf("Ann/Old with 3 files not listed:\n%s", body)
	}
	if strings.Contains(body, "Scans") || strings.Contains(body, "<span>Fog</span>") || strings.Contains(body, "SACD") || strings.Contains(body, "<span>Bob</span>") || strings.Contains(body, "<span>Zed</span>") {
		t.Error("a folder in or above an album listed")
	}
}

// A soundtrack beside its artist is listed apart from a folder that fits
// no rule, with the rule it escaped.
func TestUpkeepRule(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	folders := testkit.Folders(t)
	lib := folders[model.RootLibrary]
	score := model.Tags{"ALBUM": {"Fog"}, "ALBUMARTIST": {"Ann"}, "TITLE": {"A"}, model.TagReleaseType: {"soundtrack"}}
	testkit.Audio(t, filepath.Join(lib, "Ann/Fog/01.flac"), score)
	testkit.Audio(t, filepath.Join(lib, "Odd/Fog/01.flac"), with(score, "ALBUM", "Sea"))
	testkit.Audio(t, filepath.Join(lib, "Bo/Wrong/01.flac"), model.Tags{"ALBUM": {"Sky"}, "ALBUMARTIST": {"Bo"}, "TITLE": {"A"}})
	// Capitals aside, Cy/dew is where the general rule wants it. Nameless
	// has no name for the general rule; that must not stop the scan.
	testkit.Audio(t, filepath.Join(lib, "Cy/dew/01.flac"), with(with(score, "ALBUMARTIST", "Cy"), "ALBUM", "Dew"))
	testkit.Audio(t, filepath.Join(lib, "Nameless/Rain/01.flac"), with(with(score, "ALBUMARTIST", " "), "ALBUM", "Rain"))
	r, err := paths.New(settings.Paths{Rules: []settings.PathRule{
		{When: map[string]string{"albumtypes": "soundtrack"}, Path: "Soundtracks/$album/$title"},
		{Path: "$albumartist/$album/$title"},
	}, Replace: []settings.Replacement{{Find: `\s+$`, Put: ""}}})
	if err != nil {
		t.Fatal(err)
	}
	service := library.New(repos.NewAlbums(d), repos.NewMark(d), folders, r)
	if _, err := service.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}

	server := serve(t, d, service)
	_, rule := get(t, server, "/wartung?art=rule", "de")
	for _, want := range []string{"Sonderregel nicht befolgt", "<span>Soundtracks</span>", "<code>albumtypes: soundtrack</code>", "<span>dew</span>"} {
		if !strings.Contains(rule, want) {
			t.Errorf("rule: no %q", want)
		}
	}
	if strings.Contains(rule, "Odd") || strings.Contains(rule, "Wrong") {
		t.Error("rule: a folder no rule wants listed")
	}

	// Odd/Fog fits neither rule, Bo/Wrong not the general one.
	_, folder := get(t, server, "/wartung?art=folder", "de")
	for _, want := range []string{"<span>Odd</span>", "<span>Wrong</span>"} {
		if !strings.Contains(folder, want) {
			t.Errorf("folder: no %q", want)
		}
	}
	if strings.Contains(folder, "<span>Ann</span>") {
		t.Error("folder: the soundtrack listed")
	}
}

// Lyrics left in Soundtracks/Fog after the album moved to Ann/Fog are
// proposed for Ann/Fog, one of them where a lyric already lies.
func TestUpkeepLyrics(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	folders := testkit.Folders(t)
	lib := folders[model.RootLibrary]
	fog := model.Tags{"ALBUM": {"Fog"}, "ALBUMARTIST": {"Ann"}, "TITLE": {"A"}}
	testkit.Audio(t, filepath.Join(lib, "Ann/Fog/01.01 - A.flac"), fog)
	testkit.Audio(t, filepath.Join(lib, "Ann/Fog/01.02 - B.flac"), with(fog, "TITLE", "B"))
	testkit.Audio(t, filepath.Join(lib, "Soundtracks/Sky/01.01 X.flac"), model.Tags{"ALBUM": {"Sky"}, "ALBUMARTIST": {"Bo"}, "TITLE": {"X"}})
	for _, name := range []string{"Ann/Fog/01.01 - A.lrc", "Soundtracks/Fog/01.01  Ann - A.lrc", "Soundtracks/Fog/01.02  Ann - B.lrc", "Soundtracks/Fog/cover.jpg"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(lib, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(lib, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	service := library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t))
	if _, err := service.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}

	server := serve(t, d, service)
	_, body := get(t, server, "/wartung?art=lyrics", "de")
	for _, want := range []string{"Liedtexte am alten Ort", `href="/album/Ann/Fog"`, "<span>Soundtracks</span><i>/</i><span>Fog</span>",
		`data-label="Liedtexte">2<`, `data-label="Schon vorhanden">1<`} {
		if !strings.Contains(body, want) {
			t.Errorf("no %q:\n%s", want, body)
		}
	}
}

// A folder with nothing in it shows as a folder without music too.
func TestUpkeepEmpty(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	folders := testkit.Folders(t)
	lib := folders[model.RootLibrary]
	testkit.Audio(t, filepath.Join(lib, "Ann/Fog/01.flac"), model.Tags{"ALBUM": {"Fog"}, "ALBUMARTIST": {"Ann"}, "TITLE": {"A"}})
	if err := os.MkdirAll(filepath.Join(lib, "Cy/Gone/CD1"), 0o755); err != nil {
		t.Fatal(err)
	}
	service := library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t))
	if _, err := service.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	server := serve(t, d, service)

	_, body := get(t, server, "/wartung?art=bare", "de")
	if !strings.Contains(body, "<span>Cy</span>") || !strings.Contains(body, `data-label="Dateien">0<`) {
		t.Errorf("empty Cy not listed with 0 files:\n%s", body)
	}
}

// An album's .txt lyrics show with how many become .lrc and how many are
// spare.
func TestUpkeepPlain(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	folders := testkit.Folders(t)
	lib := folders[model.RootLibrary]
	for i, title := range []string{"A", "B"} {
		testkit.Audio(t, filepath.Join(lib, "Ann/Fog", fmt.Sprintf("01.0%d - %s.flac", i+1, title)), model.Tags{"ALBUM": {"Fog"}, "ALBUMARTIST": {"Ann"}, "TITLE": {title}, "TRACKNUMBER": {fmt.Sprint(i + 1)}})
	}
	for _, name := range []string{"01.01 - A.txt", "01.02 - B.txt", "01.02 - B.lrc"} {
		if err := os.WriteFile(filepath.Join(lib, "Ann/Fog", name), []byte("la"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	service := library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t))
	if _, err := service.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	server := serve(t, d, service)

	_, body := get(t, server, "/wartung?art=plain", "de")
	if !strings.Contains(body, "Liedtexte als .txt") || !strings.Contains(body, `data-label="Wird .lrc">1<`) || !strings.Contains(body, `data-label="Überflüssig">1<`) {
		t.Errorf("Fog with 1 to convert and 1 spare not listed:\n%s", body)
	}
}

// The inbox page shows each folder's best release, whether it is sure, and
// what stopped a search. A match is cut, not rounded: 94.6 is not sure, so
// it shows 94 %.
func TestInboxPage(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	matches := repos.NewMatches(d)
	found := []model.Found{
		{Folder: "auto/Fog", Candidates: []model.Candidate{{Title: "Fog", Artist: "Ann", Year: 2001, Match: 97}, {Title: "Fog (Live)", Artist: "Ann", Match: 60}}},
		{Folder: "preview/Sea", Candidates: []model.Candidate{{Title: "Sea", Artist: "Bo", Match: 70}}},
		{Folder: "preview/Cy", Problem: "no audio files"},
		{Folder: "preview/Dun", Candidates: []model.Candidate{{Title: "Dun", Artist: "Cy", Match: 94.6}}},
		{Folder: "bootleg/Live"},
	}
	for _, f := range found {
		if err := matches.Set(f); err != nil {
			t.Fatal(err)
		}
	}
	server := serve(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), testkit.Folders(t), rules(t)))

	_, body := get(t, server, "/eingang", "de")
	for _, want := range []string{"5 Ordner in auto", "Bootleg: behält seine Tags", "Fog – Ann (2001)", "97 %", ">sicher<", "Sea – Bo", ">wählen<", "no audio files", `data-label="Weitere">1<`, `94 % <span class="pill" data-state="warn">`} {
		if !strings.Contains(body, want) {
			t.Errorf("%q missing:\n%s", want, body)
		}
	}
}

// post sends a form with the sign-in, and the headers a browser adds.
func post(t *testing.T, server *httptest.Server, path string, form url.Values, site string) int {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, server.URL+path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if site != "" {
		req.Header.Set("Sec-Fetch-Site", site)
	}
	req.AddCookie(&http.Cookie{Name: "kontor_session", Value: tokens[server]})
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	return res.StatusCode
}

// storeForm is the form of one inbox row: it posts to the store route.
const storeForm = `action="/eingang/einlagern"`

// Each folder without an import or a problem gets a form to store it: a
// choice of its releases, best first, or only the button from bootleg.
// None for a stored folder, a problem, or with the read-only switch on.
func TestInboxStoreForm(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	matches := repos.NewMatches(d)
	for _, f := range []model.Found{
		{Folder: "preview/Sea", Candidates: []model.Candidate{{ReleaseID: "rel-1", Title: "Sea", Artist: "Bo", Year: 2001, Format: "CD", Match: 97.5}, {ReleaseID: "rel-2", Title: "Sea (Live)", Artist: "Bo", Match: 60}}},
		{Folder: "preview/Cy", Problem: "no audio files"},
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
	server, in := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders)

	_, body := get(t, server, "/eingang", "de")
	if strings.Contains(body, storeForm) {
		t.Errorf("a form while the read-only switch is on:\n%s", body)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { in.Watch(ctx, inbox.AlsoImport); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	for deadline := time.Now().Add(writesWait); !in.Writes(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for Watch to take asks")
		}
	}

	_, body = get(t, server, "/eingang", "de")
	for _, want := range []string{`name="folder" value="preview/Sea"`, `name="folder" value="bootleg/Live"`, `<option value="rel-1">Sea – Bo (2001) · CD · 97 %</option>`, `<option value="rel-2">Sea (Live) – Bo · 60 %</option>`, ">Einlagern<"} {
		if !strings.Contains(body, want) {
			t.Errorf("%q missing:\n%s", want, body)
		}
	}
	if n := strings.Count(body, storeForm); n != 2 {
		t.Errorf("%d forms, want 2 (preview/Sea, bootleg/Live; not preview/Cy with a problem):\n%s", n, body)
	}
	if strings.Count(body, "<select") != 1 {
		t.Errorf("bootleg offers a choice:\n%s", body)
	}
}

// The form queues the import and shows the page again; the album's
// state then shows. A form from another site is refused, and so is a
// store while the read-only switch is on.
func TestInboxStore(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "bootleg/Live", ".flac", 2)
	server, in := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders)

	// The search stores what the folder holds; the clock says it is quiet.
	later := time.Now().Add(2 * time.Minute)
	in.SetClock(func() time.Time { return later })
	if err := in.Pass(context.Background(), later, inbox.OnlySearch); err != nil {
		t.Fatal(err)
	}
	form := url.Values{"folder": {"bootleg/Live"}}

	if got := post(t, server, "/eingang/einlagern", form, "same-origin"); got != http.StatusConflict {
		t.Errorf("store with the read-only switch on: %d, want 409", got)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { in.Watch(ctx, inbox.AlsoImport); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	for deadline := time.Now().Add(writesWait); !in.Writes(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for Watch to take asks")
		}
	}

	if got := post(t, server, "/eingang/einlagern", form, "cross-site"); got != http.StatusForbidden {
		t.Errorf("form from another site: %d, want 403", got)
	}
	if got := post(t, server, "/eingang/einlagern", url.Values{"folder": {"bootleg/Nope"}}, "same-origin"); got != http.StatusBadRequest {
		t.Errorf("unknown folder: %d, want 400", got)
	}
	if got := post(t, server, "/eingang/einlagern", form, "same-origin"); got != http.StatusSeeOther {
		t.Fatalf("store: %d, want 303", got)
	}

	// The background run takes the ask: the row shows the album stored.
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, body := get(t, server, "/eingang", "de"); strings.Contains(body, ">eingelagert<") {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Error("the asked import left no trace on the page")
}
