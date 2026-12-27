package web_test

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"kontor/internal/drivers/ffmpeg"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// soundSeconds is long enough to be heard while pages are swapped.
const soundSeconds = "40"

// toneFile writes a tone of its own with ffmpeg in the codec, and tags it.
func toneFile(t *testing.T, path, codec, title, number string) {
	t.Helper()
	program, err := exec.LookPath(ffmpeg.Program)
	if err != nil {
		t.Skip("no ffmpeg")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(program, "-v", "error", "-y", "-f", "lavfi", "-i", "sine=frequency=330:duration="+soundSeconds,
		"-c:a", codec, "-metadata", "album=Tones", "-metadata", "album_artist=Cy", "-metadata", "title="+title,
		"-metadata", "track="+number, path).CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}

// tonesFolder holds a FLAC, which browsers play, and an ALAC with a name that
// could confuse ffmpeg, which they do not.
const tonesFolder = "Cy/Tones & more"

const (
	plainTrack = "01 plain.flac"
	oddTrack   = "-i -02 'odd' 100% #?.m4a"
)

// soundSite serves the tones, converting what has to be.
func soundSite(t *testing.T) (*httptest.Server, *library.Service, string) {
	t.Helper()
	d := testkit.Database(t)
	folders := testkit.Folders(t)
	dir := filepath.Join(folders[model.RootLibrary], tonesFolder)
	toneFile(t, filepath.Join(dir, plainTrack), "flac", "Plain", "1")
	toneFile(t, filepath.Join(dir, oddTrack), "alac", "Odd", "2")

	lib := library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t))
	if _, err := lib.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	program, err := ffmpeg.New(ffmpeg.Program)
	if err != nil {
		t.Skip("no ffmpeg")
	}
	lib.UsePlayer(ffmpeg.NewPlayer(program))
	t.Cleanup(lib.Hush)
	server, _ := serveInbox(t, d, lib, folders, nil)
	return server, lib, dir
}

func toneURL(folder, file string, extra ...string) string {
	q := url.Values{"ordner": {folder}, "datei": {file}}
	for i := 0; i+1 < len(extra); i += 2 {
		q.Set(extra[i], extra[i+1])
	}
	return "/ton/musik?" + q.Encode()
}

// hear asks as the signed-in owner and returns the answer with its body.
func hear(t *testing.T, server *httptest.Server, method, path, byteRange string) (*http.Response, []byte) {
	t.Helper()
	req, _ := http.NewRequest(method, server.URL+path, nil)
	req.AddCookie(&http.Cookie{Name: "kontor_session", Value: tokens[server]})
	if byteRange != "" {
		req.Header.Set("Range", byteRange)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res, body
}

func TestToneFile(t *testing.T) {
	server, _, dir := soundSite(t)
	file, err := os.ReadFile(filepath.Join(dir, plainTrack))
	if err != nil {
		t.Fatal(err)
	}
	path := toneURL(tonesFolder, plainTrack)

	res, body := hear(t, server, http.MethodGet, path, "")
	if res.StatusCode != 200 || !bytes.Equal(body, file) || res.Header.Get("Content-Type") != "audio/flac" {
		t.Errorf("whole: %d %s, %d of %d bytes", res.StatusCode, res.Header.Get("Content-Type"), len(body), len(file))
	}
	if got := res.Header.Get("Cache-Control"); got != "private, no-cache" {
		t.Errorf("cache %q", got)
	}
	res, body = hear(t, server, http.MethodGet, path, "bytes=10-19")
	if res.StatusCode != 206 || !bytes.Equal(body, file[10:20]) {
		t.Errorf("range: %d, %d bytes", res.StatusCode, len(body))
	}
	res, body = hear(t, server, http.MethodHead, path, "")
	if res.StatusCode != 200 || len(body) != 0 || res.ContentLength != int64(len(file)) {
		t.Errorf("head: %d, length %d", res.StatusCode, res.ContentLength)
	}
}

func TestToneRefused(t *testing.T) {
	server, _, dir := soundSite(t)
	outside := filepath.Join(t.TempDir(), "secret.flac")
	if err := os.WriteFile(outside, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}

	for name, path := range map[string]string{
		"unknown file":      toneURL(tonesFolder, "03.flac"),
		"unknown folder":    toneURL("Cy", plainTrack),
		"dots as the file":  toneURL(tonesFolder, "../Tones & more/"+plainTrack),
		"dots as folder":    toneURL(tonesFolder+"/../Tones & more", plainTrack),
		"out of the folder": toneURL("..", "secret.flac"),
		"nothing":           "/ton/musik",
	} {
		if res, body := hear(t, server, http.MethodGet, path, ""); res.StatusCode != 404 {
			t.Errorf("%s: %d %s", name, res.StatusCode, body)
		}
	}

	// A file of the catalogue that became a link out of the library.
	track := filepath.Join(dir, plainTrack)
	if err := os.Remove(track); err != nil {
		t.Fatal(err)
	}
	if res, _ := hear(t, server, http.MethodGet, toneURL(tonesFolder, plainTrack), ""); res.StatusCode != 404 {
		t.Errorf("gone file: %d", res.StatusCode)
	}
	if err := os.Symlink(outside, track); err != nil {
		t.Fatal(err)
	}
	if res, body := hear(t, server, http.MethodGet, toneURL(tonesFolder, plainTrack), ""); res.StatusCode != 404 {
		t.Errorf("link out: %d %q", res.StatusCode, body)
	}

	// Without a sign-in there is no sound.
	req, _ := http.NewRequest(http.MethodGet, server.URL+toneURL(tonesFolder, oddTrack), nil)
	res, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/anmelden" {
		t.Errorf("unsigned: %d %s", res.StatusCode, res.Header.Get("Location"))
	}
}

func TestToneConverted(t *testing.T) {
	server, _, _ := soundSite(t)

	res, whole := hear(t, server, http.MethodGet, toneURL(tonesFolder, oddTrack), "")
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "audio/mpeg" || len(whole) < 100_000 {
		t.Fatalf("converted: %d %s %d bytes %s", res.StatusCode, res.Header.Get("Content-Type"), len(whole), whole[:min(len(whole), 200)])
	}
	if res.Header.Get("Accept-Ranges") != "none" {
		t.Error("says it takes ranges")
	}
	_, rest := hear(t, server, http.MethodGet, toneURL(tonesFolder, oddTrack, "ab", "30"), "")
	if len(rest) == 0 || len(rest) > len(whole)/2 {
		t.Errorf("from 30 s of 40: %d of %d bytes", len(rest), len(whole))
	}
	// A format browsers play is converted when the browser asks for it.
	res, _ = hear(t, server, http.MethodGet, toneURL(tonesFolder, plainTrack, "um", "1"), "")
	if res.Header.Get("Content-Type") != "audio/mpeg" {
		t.Errorf("forced: %s", res.Header.Get("Content-Type"))
	}
	res, body := hear(t, server, http.MethodHead, toneURL(tonesFolder, oddTrack), "")
	if res.StatusCode != 200 || len(body) != 0 || res.Header.Get("Content-Type") != "audio/mpeg" {
		t.Errorf("head: %d", res.StatusCode)
	}
}

func TestTonePolicy(t *testing.T) {
	server := site(t)
	res, _ := hear(t, server, http.MethodGet, "/", "")
	policy := res.Header.Get("Content-Security-Policy")
	if !strings.Contains(policy, "media-src 'self';") || !strings.Contains(policy, "default-src 'none'") {
		t.Error(policy)
	}
}

// The album page offers its tracks; a broken one has no button.
func TestAlbumSounds(t *testing.T) {
	server := site(t)
	_, body := get(t, server, "/album/Ann/%5B1994%5D%20Fog%20&%20Sea", "de")
	for _, want := range []string{`data-queue="{`, "Album abspielen", `data-play="0"`, "Abspielen: Harbour", `id="player"`, "player.js"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	res, _ := hear(t, server, http.MethodGet, "/anmelden", "")
	res.Body.Close()
	if _, body := get(t, server, "/static/player.js", "de"); !strings.Contains(body, "sessionStorage") {
		t.Error("no player.js")
	}
}

// A redirect for player.js names where it leads, with the "#...".
func TestSwapRedirect(t *testing.T) {
	server := site(t)
	req, _ := http.NewRequest(http.MethodGet, server.URL+"/neues/beobachtet-nirgends", nil)
	req.Header.Set("X-Kontor-Swap", "1")
	res, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK || res.Header.Get("X-Kontor-Moved") != "/anmelden" || res.Header.Get("Location") != "" {
		t.Errorf("%d %v", res.StatusCode, res.Header)
	}
}
