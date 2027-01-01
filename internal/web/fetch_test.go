package web_test

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/fetch"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// supplies holds the fetch service a test made for its database.
var supplies = map[*sql.DB]*fetch.Service{}

// supplyOf is the fetch service of a server: the test's, else one with no
// plugins that nobody serves.
func supplyOf(t *testing.T, d *sql.DB, changes *change.Service) *fetch.Service {
	t.Helper()
	if made := supplies[d]; made != nil {
		return made
	}
	dir := t.TempDir()
	return fetch.New(fetch.Parts{Downloads: repos.NewDownloads(d), Plugins: repos.NewPlugins(d), Albums: repos.NewAlbums(d),
		Matches: repos.NewMatches(d), Changes: changes, Dir: dir, Staging: dir, Mode: fetch.Fetching})
}

// describer is a plugin that only says what it is: a sign-in, a secret
// setting and labels that are no HTML.
const describer = `read -r line
id=$(printf '%s' "$line" | sed 's/.*"id":"\([^"]*\)".*/\1/')
case $line in
*'"cmd":"describe"'*)
  printf '{"id":"%s","done":{"version":"<i>2</i>","protocol":1,"capabilities":["auth","search","fetch"],"fields":[{"key":"pass","label":"Pass"}]}}\n' "$id" ;;
*)
  printf '{"id":"%s","prompt":{"url":"javascript:alert(1)","code":"ABCD-EFGH"}}\n' "$id"
  while :; do sleep 0.05; done ;;
esac
`

// send sends a form of the page, signed in, from the given origin.
func send(t *testing.T, server, token, path, origin string, form url.Values) (int, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, server+path, strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	req.AddCookie(&http.Cookie{Name: "kontor_session", Value: token})
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(body)
}

func putPlugin(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"plugin.yaml": "command: [/bin/sh, run.sh]\n", "run.sh": describer} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// supplied serves the pages with a read-only fetch service, the plugin
// describer and a paused download that holds files.
func supplied(t *testing.T, more ...string) *httptest.Server {
	t.Helper()
	d := testkit.Database(t)
	dir := t.TempDir()
	for _, name := range append(more, "fake") {
		putPlugin(t, filepath.Join(dir, name))
	}

	downloads := repos.NewDownloads(d)
	id, err := downloads.Add(model.Download{Artist: "Ann", Title: "Paused", State: model.DownloadPaused})
	if err != nil {
		t.Fatal(err)
	}
	if err := downloads.Note(id, model.DownloadNote{Held: "fake", Reasons: []model.Flaw{{Kind: model.FlawCount, Plugin: "fake", Number: 1, Expected: 2}}}); err != nil {
		t.Fatal(err)
	}

	for folder, codecs := range map[string][]string{"Ann/Lossy": {"mp3"}, "Ann/Mixed": {"flac", "mp3"}, "Ann/Whole": {"flac"}, "Ann/Two": {"flac", "alac"}} {
		var tracks []model.TrackRow
		for i, codec := range codecs {
			tracks = append(tracks, model.TrackRow{Name: fmt.Sprintf("%d.x", i), Track: model.Track{Audio: model.Audio{Codec: codec}}})
		}
		if err := repos.NewAlbums(d).Put([]model.Entry{{Album: model.Album{Folder: folder, Artist: "Ann", Title: "Fog & Sea"}, Tracks: tracks}}); err != nil {
			t.Fatal(err)
		}
	}
	supply := fetch.New(fetch.Parts{Downloads: repos.NewDownloads(d), Plugins: repos.NewPlugins(d), Albums: repos.NewAlbums(d),
		Matches: repos.NewMatches(d), Dir: dir, Staging: filepath.Join(dir, "staging"), Mode: fetch.ReadOnly,
		Secret: "q8Zt3vXbN1mKc7RyLw5Hs0UeJf2GdPaT+oi="})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		supply.Serve(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	keep(t, supplies, d, supply)
	return serve(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), testkit.Folders(t), rules(t)))
}

// shows waits until the page of the plugins holds want and returns it.
func shows(t *testing.T, server *httptest.Server, want string) string {
	t.Helper()
	return showsAt(t, server, "/einstellungen/plugins", want)
}

func showsAt(t *testing.T, server *httptest.Server, path, want string) string {
	t.Helper()
	for end := time.Now().Add(2 * time.Minute); ; time.Sleep(10 * time.Millisecond) {
		code, body := get(t, server, path, "de")
		if code == http.StatusOK && strings.Contains(body, want) {
			return body
		}
		if time.Now().After(end) {
			t.Fatalf("no %q: %d %s", want, code, body)
		}
	}
}

func TestFetchPage(t *testing.T) {
	server := supplied(t)
	body := shows(t, server, "<strong>fake</strong>")
	for _, want := range []string{`aria-current="page">Plugins</a>`, "&lt;i&gt;2&lt;/i&gt;", "Anmelden", `type="password"`} {
		if !strings.Contains(body, want) {
			t.Errorf("no %q", want)
		}
	}
	downloads := showsAt(t, server, "/neues/holen", "Album holen")
	for _, want := range []string{`aria-current="page">Holen</a>`, "read_only ist an", "Dateien liegen schon", `href="/einstellungen/plugins"`} {
		if !strings.Contains(downloads, want) {
			t.Errorf("the downloads lack %q", want)
		}
	}

	token := tokens[server]
	save := "/einstellungen/plugins/plugin/fake/speichern"
	if code, _ := send(t, server.URL, token, save, "https://evil.example", url.Values{"f.pass": {"x"}}); code != http.StatusForbidden {
		t.Error("from another site:", code)
	}
	if code, body := send(t, server.URL, token, save, "", url.Values{"f.pass": {"hunter2-secret"}}); code != http.StatusOK ||
		strings.Contains(body, "hunter2") || !strings.Contains(body, `placeholder="gesetzt"`) {
		t.Errorf("save: %d %s", code, body)
	}

	if code, _ := send(t, server.URL, token, "/einstellungen/plugins/plugin/fake/anmelden", "", nil); code != http.StatusOK {
		t.Error("sign in:", code)
	}
	body = shows(t, server, "ABCD-EFGH")
	if strings.Contains(body, `href="javascript`) || !strings.Contains(body, "javascript:alert(1)") {
		t.Error("an address of a plugin that is none of the web")
	}
}

func TestFetchForms(t *testing.T) {
	server := supplied(t)
	shows(t, server, "<strong>fake</strong>")
	token := tokens[server]
	if code, body := send(t, server.URL, token, "/nachschub/adresse", "", url.Values{"url": {"https://example.org/a"}}); code != http.StatusOK ||
		!strings.Contains(body, "https://example.org/a") {
		t.Errorf("address: %d", code)
	}
	for path, want := range map[string]int{
		"/nachschub/adresse":                        http.StatusBadRequest,
		"/nachschub/holen":                          http.StatusBadRequest,
		"/nachschub/eintrag/99/anhalten":            http.StatusConflict,
		"/nachschub/eintrag/1/erfinden":             http.StatusNotFound,
		"/einstellungen/plugins/plugin/nobody/hoch": http.StatusNotFound,
		"/nachschub/eintrag/99/uebergeben":          http.StatusConflict,
	} {
		if code, _ := send(t, server.URL, token, path, "", nil); code != want {
			t.Errorf("%s: %d, want %d", path, code, want)
		}
	}
	if code, body := get(t, server, "/nachschub/stand", ""); code != http.StatusOK || !strings.Contains(body, `"stamp"`) {
		t.Error(code, body)
	}
}

// An album that is not lossless is looked for from its page (Z-05); without
// a plugin there is nothing to ask.
func TestBetterCopy(t *testing.T) {
	const button = "In besserer Qualität suchen"
	server := supplied(t)
	// The plugins are read beside the pages.
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(10 * time.Millisecond) {
		if _, body := get(t, server, "/album/Ann/Lossy", "de"); strings.Contains(body, button) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no button for an MP3 album")
		}
	}
	for folder, want := range map[string]bool{"Ann/Mixed": true, "Ann/Whole": false, "Ann/Two": false} {
		if _, body := get(t, server, "/album/"+folder, "de"); strings.Contains(body, button) != want {
			t.Errorf("%s: button is not %v", folder, want)
		}
	}
	if code, body := send(t, server.URL, tokens[server], "/nachschub/suchen", "", url.Values{"artist": {"Ann"}, "title": {"Fog & Sea"}}); code != http.StatusOK || !strings.Contains(body, `value="Fog &amp; Sea"`) {
		t.Errorf("%d %s", code, body)
	}
}

// A reason whose text is not kept says why.
func TestFetchReasonWithoutText(t *testing.T) {
	d := testkit.Database(t)
	downloads := repos.NewDownloads(d)
	_, err := downloads.Add(model.Download{Artist: "Ann", Title: "Old", State: model.DownloadDone,
		Note: model.DownloadNote{Reasons: []model.Flaw{{Kind: model.FlawPlugin, Plugin: "fake"}}}})
	if err != nil {
		t.Fatal(err)
	}
	server := serve(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), testkit.Folders(t), rules(t)))
	showsAt(t, server, "/neues/holen", "<li>fake: Meldung nicht gezeigt, sie könnte einen Schlüssel aus der Adresse enthalten</li>")
}
