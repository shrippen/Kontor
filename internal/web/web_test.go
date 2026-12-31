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
	"sync"
	"testing"
	"time"

	"go.senan.xyz/taglib"
	"golang.org/x/crypto/bcrypt"

	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/files"
	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/paths"
	"kontor/internal/repos"
	"kontor/internal/services/auth"
	"kontor/internal/services/change"
	"kontor/internal/services/history"
	"kontor/internal/services/inbox"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
	"kontor/internal/services/menu"
	"kontor/internal/services/prepare"
	"kontor/internal/services/waiting"
	"kontor/internal/services/watch"
	"kontor/internal/settings"
	"kontor/internal/testkit"
	"kontor/internal/web"
)

// writesWait is how long a test waits for Watch to take asks.
const writesWait = 30 * time.Second

// site serves a catalogue of two albums, one with a cover and lyrics.
func site(t *testing.T) *httptest.Server {
	t.Helper()
	d := testkit.Database(t)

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

// passwordHash is its hash, made once and at the least cost: nearly every
// test signs in, and the real cost took a second each under the race detector.
var passwordHash = sync.OnceValue(func() string {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	if err != nil {
		panic(err)
	}
	return string(hash)
})

// serve starts the pages, with a sign-in the requests of get carry.
func serve(t *testing.T, d *sql.DB, lib *library.Service) *httptest.Server {
	t.Helper()
	server, _ := serveInbox(t, d, lib, testkit.Folders(t), nil)
	return server
}

// serveInbox is serve on these folders, also giving the inbox the pages use.
// words finds the lyrics of the previews, nil none.
func serveInbox(t *testing.T, d *sql.DB, lib *library.Service, folders files.Folders, words prepare.Lyrics) (*httptest.Server, *inbox.Service) {
	t.Helper()
	return serveAsking(t, d, lib, folders, words, nil)
}

// serveAsking is serveInbox whose inbox asks this MusicBrainz.
func serveAsking(t *testing.T, d *sql.DB, lib *library.Service, folders files.Folders, words prepare.Lyrics, mb *musicbrainz.Client) (*httptest.Server, *inbox.Service) {
	t.Helper()
	if err := repos.NewAuth(d).SetPassword(passwordHash()); err != nil {
		t.Fatal(err)
	}
	signIn := auth.New(repos.NewAuth(d))
	token, err := signIn.SignIn(auth.Sender{Name: "test"}, password)
	if err != nil {
		t.Fatal(err)
	}
	changes := change.New(repos.NewChanges(d), repos.NewMark(d), apply.New(folders, apply.Writable), folders)
	if err := (change.Libraries{model.MusicLibrary: changes}).Adopt(model.MusicLibrary); err != nil {
		t.Fatal(err)
	}
	queue := jobs.New()
	lib.UseChanges(changes, queue)
	albums := repos.NewAlbums(d)
	byRules := prepare.Rules{Paths: rules(t), Sure: 95, Quiet: neverQuiet, Again: []time.Duration{24 * time.Hour, 72 * time.Hour}, Books: bookInboxes(d)}
	in := inboxOn(t, withGenres(d, prepare.New(folders, mb, words, changes, albums, byRules)), folders, changes, repos.NewMatches(d), albums, byRules, queue)
	keep(t, queues, in, queue)
	keep(t, libraries, in, change.Libraries{model.MusicLibrary: changes})
	past := history.New(libraries[in], repos.NewChanges(d), queue)
	keep(t, pasts, in, past)
	supply := supplyOf(t, d, changes)
	novels, artists := shelves(d), watch.New(repos.NewWatched(d), repos.NewAlbums(d), nil, nil, supply)
	care := careOf(t, novels)
	pulse := repos.NewPulse(d)
	t.Cleanup(func() { pulse.Close() })
	lib.UseBeat(pulse.Beat)
	state, texts, albumCare := asKontor(t, d, folders, changes, lib, queue, in, novels, care, past)
	type counts = []menu.Counter
	numbers := menu.New(pulse, menu.Sources{Inbox: counts{in.Waiting, novels.Waiting}, News: counts{artists.Fresh},
		Upkeep: counts{lib.Found}, Books: care.Found, Health: counts{state.Warnings},
		Unsure: func() string { return in.Unsure() + novels.Unsure() }})
	server := httptest.NewServer(web.Handler(web.Parts{
		Library: lib, AlbumCare: albumCare, Books: novels, Care: care, Originals: originalsOf(t, novels), Inbox: in, History: past, Artists: artists, Fetch: supply,
		Waiting: waiting.New(folders, repos.NewDrafts(d), repos.NewMatches(d), entered{}, queue),
		Lyrics:  texts, Auth: signIn, Counts: numbers, Health: state, Finds: findsOf(t, d), Concerts: concertsOf(t, d), Volumes: volumesOf(t, d),
		Version: "1.2.3", Trusted: proxies[t], Runs: web.Runs{Rescan: func() {}, Queues: []*jobs.Queue{queue}}, Chores: func() []model.Chore { return choresAt[d] },
	}))
	t.Cleanup(server.Close)
	keep(t, tokens, server, token)
	keep(t, signIns, server, signIn)
	keep(t, databases, server, d)
	keep(t, healths, server, state)
	return server, in
}

// neverQuiet keeps the inbox of a test from searching, which has no
// MusicBrainz: with 30 s a slow machine got that far and crashed.
// A test that wants a folder listed runs a pass that much later itself.
const neverQuiet = time.Hour

// keep remembers what belongs to a server or database of a test until it ends:
// whatever stays in a map keeps its server in memory, with all parsed pages.
func keep[K comparable, V any](t testing.TB, in map[K]V, key K, value V) {
	in[key] = value
	t.Cleanup(func() { delete(in, key) })
}

// queues holds the queue of each inbox, which watching serves.
var queues = map[*inbox.Service]*jobs.Queue{}

// libraries holds those of each inbox; a test adds more before it asks for a page.
var libraries = map[*inbox.Service]change.Libraries{}

// databases holds that of each server.
var databases = map[*httptest.Server]*sql.DB{}

// signIns holds the sign-in service of each server.
var signIns = map[*httptest.Server]*auth.Service{}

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
		{"/", "de", []string{"2 Alben</p>", "1990", "ohne Jahr", "Fog &amp; Sea"}},
		{"/?farbe=words", "en", []string{"Colour by", "Synced", "Instrumental"}},
		{"/bibliothek", "de", []string{"2 Alben", "Fog &amp; Sea", "Quiet"}},
		{"/bibliothek?ansicht=liste&texte=instrumental", "de", []string{"1 Alben", "Quiet"}},
		{"/bibliothek?q=fog", "en", []string{"1 albums", "Fog &amp; Sea"}},
		{"/bibliothek?seite=100000000000000000", "de", []string{"2 Alben"}},
		{"/wartung", "de", []string{"Wartung", "Jahr fehlt oder unplausibel", "Kein Cover", "?art=cover"}},
		{"/wartung?art=year", "en", []string{"Year missing or unlikely", "Quiet", `data-label="Album"`, "cards-sm",
			`id="liste"`, `href="/wartung?art=cover#liste"`, `href="/wartung?art=year#liste" aria-current="true"`}},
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

// speedFolders is how many inbox folders the page lists, speedThere of them
// with an album in the library already.
const (
	speedFolders = 1000
	speedThere   = 700
)

// speedInbox fills the inbox page: many folders, some of whose release
// is in the library, with tracks that carry lyrics.
func speedInbox(t *testing.T, d *sql.DB) {
	t.Helper()
	lyrics := strings.Repeat("la la la\n", 200)
	var entries []model.Entry
	matches := repos.NewMatches(d)
	for i := range speedFolders {
		release := fmt.Sprintf("rel-%d", i)
		if i < speedThere {
			entry := model.Entry{Album: model.Album{Folder: fmt.Sprintf("Lib/[2000] There %d", i), ReleaseID: release, Tracks: 12}}
			for n := range 12 {
				entry.Tracks = append(entry.Tracks, model.TrackRow{
					Track: model.Track{Length: time.Minute, Audio: model.Audio{Codec: "flac", SampleRate: 44100, BitDepth: 16}, Tags: model.Tags{"LYRICS": {lyrics}}},
					Name:  fmt.Sprintf("%02d.flac", n), Number: n + 1})
			}
			entries = append(entries, entry)
		}
		found := model.Found{Folder: fmt.Sprintf("preview/Folder %d", i), Sound: model.Sound{Tracks: 12, Codec: "flac", SampleRate: 44100, BitDepth: 16},
			Candidates: []model.Candidate{{ReleaseID: release, Title: "T", Artist: "A", Tracks: 12, Match: 99}}}
		if err := matches.Set(found); err != nil {
			t.Fatal(err)
		}
	}
	if err := repos.NewAlbums(d).Put(entries); err != nil {
		t.Fatal(err)
	}
}

// A page of a full collection answers within the budget.
func TestSpeed(t *testing.T) {
	skipRaced(t)

	d := testkit.Database(t)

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
	speedInbox(t, d)
	speedHistory(t, d) // the inbox looks up what became of each folder
	speedCutoffs(t, d)
	speedDiscover(t, d)
	speedTracks(t, d)

	folders := testkit.Folders(t)
	server, _ := serveInbox(t, d, library.New(albums, repos.NewMark(d), folders, rules(t)), folders, nil)
	for _, path := range []string{"/eingang", "/", "/?farbe=words", "/bibliothek", "/bibliothek?ansicht=liste&sortierung=artist", "/bibliothek?q=album%2012", "/wartung", "/wartung?art=noid", "/gesundheit/diagnose", "/entdecken", "/suche?q=a", "/suche?teil=1&q=album%2012"} {
		timed(t, server, path)
	}
	// A write has the menu count anew.
	written := func() { speedWrite(t, d) }
	for _, path := range []string{"/wartung", "/wartung?art=fake"} {
		get(t, server, path, "de")
		within(t, path+" after a write", pageBudget, func() {
			written()
			get(t, server, path, "de")
		})
	}
	if err := albums.SetShut(speedShut("Artist")); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/", "/wartung"} {
		timed(t, server, path)
	}
}

// speedCutoffs gives each album 18 measured files; one album in 20 is suspect.
func speedCutoffs(t *testing.T, d *sql.DB) {
	t.Helper()
	const measured = `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 18)`
	for _, query := range []string{
		measured + ` INSERT OR IGNORE INTO files (folder, name, size, changed) SELECT folder, printf('%02d.flac', i), 1000, 1 FROM albums, n`,
		`INSERT INTO cutoffs (folder, name, size, changed, hz, drop_db, rest_db)
			SELECT folder, name, size, changed, IIF(rowed % 20 = 0, 16000, 21500), 80, -80 FROM files
			JOIN (SELECT folder, row_number() OVER (ORDER BY folder) AS rowed FROM albums) USING (folder)`,
	} {
		if _, err := d.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
}

// speedWrite writes something, as any work does.
func speedWrite(t *testing.T, d *sql.DB) {
	t.Helper()
	if _, err := d.Exec("INSERT OR REPLACE INTO fake_hidden (folder, measured) VALUES ('none', '')"); err != nil {
		t.Fatal(err)
	}
}

// speedShut are many folders nobody may look into, as after a copy that lost the
// rights of each.
func speedShut(artist string) (out model.Shut) {
	for i := range 500 {
		out = append(out, fmt.Sprintf("%s %d/Scans %d", artist, i%200, i))
	}
	return out
}

// timed checks that a page answers within the budget.
func timed(t *testing.T, server *httptest.Server, path string) {
	t.Helper()
	get(t, server, path, "de") // warm up
	within(t, path, pageBudget, func() {
		if code, _ := get(t, server, path, "de"); code != http.StatusOK {
			t.Errorf("%s: %d", path, code)
		}
	})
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
	d := testkit.Database(t)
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
	for _, want := range []string{"Doppelt", "<span>Fog (MP3)</span>", `data-label="Format">MP3`, `data-label="Format">FLAC`} {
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
	d := testkit.Database(t)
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
	if !strings.Contains(body, "Ordner ohne Musik<small>") {
		t.Errorf("no folder without music:\n%s", body)
	}
	_, body = get(t, server, "/wartung?art=bare", "de")
	if !strings.Contains(body, "<span>Old</span>") || !strings.Contains(body, `data-label="Dateien">3<`) {
		t.Errorf("Ann/Old with 3 files not listed:\n%s", body)
	}
	if strings.Contains(body, "Scans") || strings.Contains(body, "<span>Fog</span>") || strings.Contains(body, "SACD") || strings.Contains(body, "<span>Bob</span>") || strings.Contains(body, "<span>Zed</span>") {
		t.Error("a folder in or above an album listed")
	}
}

// The page names each damaged file and what is wrong with it, and how many
// files were checked (Z-02).
func TestUpkeepDamaged(t *testing.T) {
	d := testkit.Database(t)
	albums, file := repos.NewAlbums(d), model.File{Name: "1.flac", Size: 7, Changed: time.Unix(1, 0)}
	entry := model.Entry{Album: model.Album{Folder: "Ann/Fog", Title: "Fog"}, Tracks: []model.TrackRow{{Track: model.Track{Size: file.Size, Changed: file.Changed}, Name: file.Name}}}
	if err := albums.Put([]model.Entry{entry}); err != nil {
		t.Fatal(err)
	}
	if err := albums.SetChecked(model.AlbumFile{Folder: "Ann/Fog", File: file}, model.Cut); err != nil {
		t.Fatal(err)
	}
	folders := testkit.Folders(t)
	server, _ := serveInbox(t, d, library.New(albums, repos.NewMark(d), folders, rules(t)), folders, nil)
	_, body := get(t, server, "/wartung?art=damaged", "de")
	for _, want := range []string{"<code>1.flac</code>: das Ende fehlt", "1 von 1 Dateien", "Beschädigte Dateien"} {
		if !strings.Contains(body, want) {
			t.Errorf("%q missing:\n%s", want, body)
		}
	}
}

// A soundtrack beside its artist is listed apart from a folder that fits
// no rule, with the rule it escaped.
func TestUpkeepRule(t *testing.T) {
	d := testkit.Database(t)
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
	d := testkit.Database(t)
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
	d := testkit.Database(t)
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
	d := testkit.Database(t)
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
	if !strings.Contains(body, `href="/wartung/liedtexte?album=Ann%2FFog">In .lrc umwandeln<span`) {
		t.Errorf("no way to convert right in the row:\n%s", body)
	}
}

// The inbox page shows each folder's best release, whether it is sure, and
// what stopped a search. A match is cut, not rounded: 94.6 is not sure, so
// it shows 94 %.
func TestInboxPage(t *testing.T) {
	d := testkit.Database(t)
	matches := repos.NewMatches(d)
	found := []model.Found{
		{Folder: "auto/Fog", Candidates: []model.Candidate{{Title: "Fog", Artist: "Ann", Year: 2001, Match: 97}, {Title: "Fog (Live)", Artist: "Ann", Match: 60}}},
		{Folder: "preview/Sea", Candidates: []model.Candidate{{Title: "Sea", Artist: "Bo", Match: 70}}},
		{Folder: "preview/Cy", Problem: model.FolderProblem{Kind: model.ProblemOther, Text: "no audio files"}},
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
	for _, want := range []string{"5 Ordner im Eingang", "Bootleg: behält seine Tags", "Fog – Ann (2001)", "97 %", ">sicher<", "Sea – Bo", ">prüfen<", "no audio files", `· 94 %</span></div>`, `data-state="warn">prüfen<`} {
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
