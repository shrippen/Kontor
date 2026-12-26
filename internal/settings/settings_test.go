package settings

import (
	"maps"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
)

func load(t *testing.T, text string) (Settings, error) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return Load(dir)
}

func TestLoad(t *testing.T) {
	set, err := load(t, "inbox: /a/in\nlibrary: /a/lib/\ntrash: /a/library-trash\n")
	if err != nil {
		t.Fatal(err)
	}
	if !set.ReadOnly {
		t.Error("writes without being asked to")
	}
	if set.ScanEvery != 6*time.Hour {
		t.Errorf("scan_every %v", set.ScanEvery)
	}
	if set.Sure != 95 {
		t.Errorf("sure %d, want 95 (E-05)", set.Sure)
	}
	if set.QuietFor != 30*time.Second {
		t.Errorf("quiet_for %v, want 30s (E-06)", set.QuietFor)
	}
	if want := []time.Duration{24 * time.Hour, 72 * time.Hour, 168 * time.Hour}; !slices.Equal(set.SearchAgain, want) {
		t.Errorf("search_again %v, want %v (W-01)", set.SearchAgain, want)
	}

	set, err = load(t, "inbox: /a/in\nlibrary: /a/lib/\ntrash: /a/library-trash\nscan_every: 30m\n")
	if err != nil || set.ScanEvery != 30*time.Minute {
		t.Errorf("scan_every 30m: %v %v", set.ScanEvery, err)
	}

	set, err = load(t, "inbox: /a/in\nlibrary: /a/lib/\ntrash: /a/library-trash\nsure: 90\n")
	if err != nil || set.Sure != 90 {
		t.Errorf("sure 90: %v %v", set.Sure, err)
	}

	set, err = load(t, "inbox: /a/in\nlibrary: /a/lib/\ntrash: /a/library-trash\nquiet_for: 2m\n")
	if err != nil || set.QuietFor != 2*time.Minute {
		t.Errorf("quiet_for 2m: %v %v", set.QuietFor, err)
	}

	set, err = load(t, "inbox: /a/in\nlibrary: /a/lib/\ntrash: /a/library-trash\nsearch_again: [12h]\n")
	if err != nil || !slices.Equal(set.SearchAgain, []time.Duration{12 * time.Hour}) {
		t.Errorf("search_again 12h: %v %v", set.SearchAgain, err)
	}
}

func TestLoadRefuses(t *testing.T) {
	for name, text := range map[string]string{
		"empty":           "",
		"never again":     "inbox: /in\nlibrary: /lib\ntrash: /trash\nsearch_again: []\n",
		"again at once":   "inbox: /in\nlibrary: /lib\ntrash: /trash\nsearch_again: [24h, 1m]\n",
		"relative":        "inbox: in\nlibrary: /lib\ntrash: /trash\n",
		"trash inside":    "inbox: /in\nlibrary: /lib\ntrash: /lib/trash\n",
		"same folder":     "inbox: /lib\nlibrary: /lib\ntrash: /trash\n",
		"unknown field":   "inbox: /in\nlibrary: /lib\ntrash: /trash\nreadonly: false\n",
		"scan too often":  "inbox: /in\nlibrary: /lib\ntrash: /trash\nscan_every: 10s\n",
		"sure too low":    "inbox: /in\nlibrary: /lib\ntrash: /trash\nsure: 50\n",
		"quiet too short": "inbox: /in\nlibrary: /lib\ntrash: /trash\nquiet_for: 5s\n",
		"target positive": "inbox: /in\nlibrary: /lib\ntrash: /trash\nloudness_target: 18\n",
		"sure over 100":   "inbox: /in\nlibrary: /lib\ntrash: /trash\nsure: 101\n",
	} {
		if _, err := load(t, text); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// The shop of Audible is Germany's unless another is named; one that is none
// is refused.
func TestLibraryShop(t *testing.T) {
	for audible, want := range map[string]string{"": "de", "audible: uk, ": "uk", "audible: UK, ": "", "audible: com, ": ""} {
		set, err := load(t, "inbox: /a/in\nlibrary: /a/lib\ntrash: /a/trash\nlibraries:\n  - { name: books, kind: audiobook, "+audible+"library: /a/books, trash: /a/trash-books }\n")
		if want == "" {
			if err == nil || !strings.Contains(err.Error(), "audible: one of au, ca, de") {
				t.Errorf("%q: %v", audible, err)
			}
			continue
		}
		if err != nil || set.Libraries[0].Shop() != want {
			t.Errorf("%q: %v, %v", audible, set.Libraries, err)
		}
	}
}

// More libraries share the inbox and have folders of their own (G-01).
func TestLoadLibraries(t *testing.T) {
	const music = "inbox: /a/in\nlibrary: /a/lib\ntrash: /a/trash\n"
	const books = "libraries:\n  - { name: books, kind: audiobook, library: /a/books/, trash: /a/trash-books }\n"

	set, err := load(t, music)
	if err != nil || len(set.Libraries) != 0 {
		t.Errorf("music alone: %v %v", set.Libraries, err)
	}
	set, err = load(t, music+books+"  - { name: dramas, kind: audiobook, library: /a/dramas, trash: /a/trash-dramas }\n")
	if err != nil || len(set.Libraries) != 2 {
		t.Fatalf("two more: %v %v", set.Libraries, err)
	}
	want := map[model.Root]string{model.RootInbox: "/a/in", model.RootLibrary: "/a/books", model.RootTrash: "/a/trash-books"}
	if got := set.FoldersOf(set.Libraries[0]); !maps.Equal(got, want) {
		t.Errorf("folders %v, want %v", got, want)
	}
	if got := set.Folders()[model.RootLibrary]; got != "/a/lib" {
		t.Errorf("music in %s", got)
	}

	for line, want := range map[string]string{
		"{ kind: audiobook, library: /b, trash: /bt }":                        "name",
		"{ name: ' ', kind: audiobook, library: /b, trash: /bt }":             "name",
		"{ name: books, kind: audiobook, library: /b, trash: /bt }":           "two are named",
		"{ name: b, library: /b, trash: /bt }":                                "kind",
		"{ name: b, kind: music, library: /b, trash: /bt }":                   "kind",
		"{ name: b, kind: audiobook, trash: /bt }":                            "absolute",
		"{ name: b, kind: audiobook, library: /b }":                           "absolute",
		"{ name: b, kind: audiobook, library: b, trash: /bt }":                "absolute",
		"{ name: b, kind: audiobook, library: /a/lib, trash: /bt }":           "lies in",
		"{ name: b, kind: audiobook, library: /a/lib/b, trash: /bt }":         "lies in",
		"{ name: b, kind: audiobook, library: /a, trash: /bt }":               "lies in",
		"{ name: b, kind: audiobook, library: /a/in/b, trash: /bt }":          "lies in",
		"{ name: b, kind: audiobook, library: /a/books/b, trash: /bt }":       "lies in",
		"{ name: b, kind: audiobook, library: /b, trash: /b/t }":              "lies in",
		"{ name: b, kind: audiobook, library: /b, trash: /a/lib/t }":          "lies in",
		"{ name: b, kind: audiobook, library: /b, trash: /a/trash }":          "lies in",
		"{ name: b, kind: audiobook, library: /b, trash: /a/trash-books }":    "lies in",
		"{ name: b, kind: audiobook, library: /b, trash: /a/trash-books/b }":  "lies in",
		"{ name: b, kind: audiobook, library: /b, trash: /bt, inbox: /b-in }": "inbox",
	} {
		if _, err := load(t, music+books+"  - "+line+"\n"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", line, err, want)
		}
	}
}

func TestNavidrome(t *testing.T) {
	const folders = "inbox: /a/in\nlibrary: /a/lib\ntrash: /a/trash\n"
	set, err := load(t, folders)
	if err != nil || set.Navidrome != "" || set.NavidromeLibrary != 1 {
		t.Errorf("default: %q %d %v", set.Navidrome, set.NavidromeLibrary, err)
	}
	set, err = load(t, folders+"navidrome: https://music.example:4533/navi\nnavidrome_library: 3\n")
	if err != nil || set.Navidrome != "https://music.example:4533/navi" || set.NavidromeLibrary != 3 {
		t.Errorf("set: %q %d %v", set.Navidrome, set.NavidromeLibrary, err)
	}

	for _, line := range []string{"navidrome_library: 0", "navidrome_library: -1"} {
		if _, err := load(t, folders+line+"\n"); err == nil {
			t.Errorf("%s: accepted", line)
		}
	}
	for _, address := range []string{"navi:4533", "ftp://navi", "http://", "http://navi/?u=a", "http://navi/#x",
		"http://admin:hunter2@navi", "admin:hunter2@navi", "http://admin:12/hunter2@navi", "http://admin:hunter2 x@navi", "http://navi:hunter2"} {
		_, err := load(t, folders+"navidrome: \""+address+"\"\n")
		if err == nil {
			t.Errorf("%s: accepted", address)
		} else if strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%s: repeated in %v", address, err)
		}
	}
}

// Answers of other services are kept a week, misses a day; 0s keeps none
// (A-14).
func TestLoadAnswers(t *testing.T) {
	const folders = "inbox: /a/in\nlibrary: /a/lib\ntrash: /a/trash\n"
	for text, want := range map[string][2]time.Duration{
		"":                                  {168 * time.Hour, 24 * time.Hour},
		"answers_for: 1h\nmisses_for: 5m\n": {time.Hour, 5 * time.Minute},
		"answers_for: 0s\nmisses_for: 0s\n": {0, 0},
	} {
		set, err := load(t, folders+text)
		if got := [2]time.Duration{set.AnswersFor, set.MissesFor}; err != nil || got != want {
			t.Errorf("%q: %v %v, want %v", text, got, err, want)
		}
	}

	for _, text := range []string{"answers_for: -1h\n", "misses_for: -1s\n"} {
		if _, err := load(t, folders+text); err == nil {
			t.Errorf("%q: accepted", text)
		}
	}
}

// Artists get their English name without a line in kontor.yaml (T-04).
func TestLoadArtistLanguage(t *testing.T) {
	const folders = "inbox: /a/in\nlibrary: /a/lib\ntrash: /a/trash\n"
	for text, want := range map[string]model.ArtistNames{"": model.NamesEnglish, "artist_language: original\n": model.NamesOriginal} {
		if set, err := load(t, folders+text); err != nil || set.ArtistLanguage != want {
			t.Errorf("%q: %v %v, want %v", text, set.ArtistLanguage, err, want)
		}
	}
	if _, err := load(t, folders+"artist_language: de\n"); err == nil {
		t.Error("de: accepted")
	}
}

// Genres are asked for without a line in kontor.yaml (E-17).
func TestLoadGenres(t *testing.T) {
	const folders = "inbox: /a/in\nlibrary: /a/lib\ntrash: /a/trash\n"
	for text, want := range map[string]bool{"": true, "genres: false\n": false} {
		if set, err := load(t, folders+text); err != nil || set.Genres != want {
			t.Errorf("%q: %v %v, want %v", text, set.Genres, err, want)
		}
	}
}

// Fingerprints are asked for without a line in kontor.yaml (E-16).
func TestLoadFingerprint(t *testing.T) {
	const folders = "inbox: /a/in\nlibrary: /a/lib\ntrash: /a/trash\n"
	for text, want := range map[string]bool{"": true, "fingerprint: false\n": false} {
		if set, err := load(t, folders+text); err != nil || set.Fingerprint != want {
			t.Errorf("%q: %v %v, want %v", text, set.Fingerprint, err, want)
		}
	}
}

// A mistake below "paths:" is named as such, not the line itself.
func TestReadPathsWrong(t *testing.T) {
	for text, want := range map[string]string{
		"paths:\n  rules:\n    - pfad: $album/$title":      "pfad",
		"paths:\n  max_nam: 3":                             "max_nam",
		"paths:\n  max_name: lang":                         "lang",
		"rules:\n  - pfad: $album/$title":                  "pfad",
		"paths:\n  rules:\n    - path: $a\n      path: $b": "already defined",
		"paths:\n  rules: []\n  rules: []":                 "already defined",
		"paths:\n  rules: []\npaths:\n  rules: []":         "already defined",
		"paths: {}\nlyrics: true":                          "lyrics",
	} {
		if _, err := ReadPaths(text); err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "field paths") {
			t.Errorf("%q: %v", text, err)
		}
	}
	for _, text := range []string{"", "paths:", "paths:\n  rules: []"} {
		if got, err := ReadPaths(text); err != nil || len(got.Rules) != 0 {
			t.Errorf("%q: %+v, %v", text, got, err)
		}
	}
}

// Each library takes its books from the folder of auto named like its own; two
// cannot share one.
func TestLibraryInbox(t *testing.T) {
	const folders = "inbox: /a/in\nlibrary: /a/lib\ntrash: /a/trash\nlibraries:\n"
	entry := func(name, folder string) string {
		return "  - { name: " + name + ", kind: audiobook, library: " + folder + ", trash: /a/trash-" + name + " }\n"
	}
	set, err := load(t, folders+entry("novels", "/b/Audiobooks/")+entry("plays", "/b/AudioDrama"))
	if err != nil || set.Libraries[0].Inbox() != "auto/Audiobooks" || set.Libraries[1].Inbox() != "auto/AudioDrama" || set.Libraries[1].PreviewInbox() != "preview/AudioDrama" {
		t.Errorf("%+v, %v", set.Libraries, err)
	}
	_, err = load(t, folders+entry("novels", "/b/Audiobooks")+entry("plays", "/c/audiobooks"))
	if err == nil || !strings.Contains(err.Error(), "novels and plays") || !strings.Contains(err.Error(), "auto/audiobooks") {
		t.Errorf("two of one name: %v", err)
	}

	// Nor two that differ only in how the umlaut is written.
	_, err = load(t, folders+entry("novels", "/b/H\u00f6rb\u00fccher")+entry("plays", "/c/ho\u0308rbu\u0308cher"))
	if err == nil || !strings.Contains(err.Error(), "novels and plays") {
		t.Errorf("one name written two ways: %v", err)
	}

	// The same letters in another case, as the inboxes take them.
	for a, b := range map[string]string{
		"t\u0308x":                       "T\u0308x",
		"\u03bb\u03bf\u03b3\u03bf\u03c2": "\u039b\u039f\u0393\u039f\u03a3",
		"\u0130x":                        "ix",
	} {
		if _, err = load(t, folders+entry("novels", "/b/"+a)+entry("plays", "/c/"+b)); err == nil || !strings.Contains(err.Error(), "novels and plays") {
			t.Errorf("%+q and %+q: %v", a, b, err)
		}
	}
}

// Trusted proxies are addresses or networks, none by default; what is
// neither, or would trust everyone, is refused.
func TestTrustedProxies(t *testing.T) {
	const folders = "inbox: /a/in\nlibrary: /a/lib\ntrash: /a/trash\n"
	set, err := load(t, folders)
	if err != nil || len(set.Proxies()) != 0 {
		t.Errorf("default: %v %v", set.Proxies(), err)
	}

	set, err = load(t, folders+"trusted_proxies: [172.18.0.0/16, 172.19.3.4/16, 192.0.2.7, \"::1\", \"fd00::/8\"]\n")
	want := []netip.Prefix{netip.MustParsePrefix("172.18.0.0/16"), netip.MustParsePrefix("172.19.0.0/16"),
		netip.MustParsePrefix("192.0.2.7/32"), netip.MustParsePrefix("::1/128"), netip.MustParsePrefix("fd00::/8")}
	if err != nil || !slices.Equal(set.Proxies(), want) {
		t.Errorf("%v %v, want %v", set.Proxies(), err, want)
	}

	for entry, says := range map[string]string{
		"caddy":               "need an address or a network",
		`""`:                  "need an address or a network",
		"172.18.0.0/33":       "need an address or a network",
		"172.18.0.2:80":       "need an address or a network",
		`"fe80::1%eth0"`:      "need an address or a network",
		`"::ffff:172.18.0.2"`: "need an address or a network",
		"0.0.0.0/0":           "would trust every address",
		`"::/0"`:              "would trust every address",
		"10.1.2.3/0":          "would trust every address",
	} {
		_, err := load(t, folders+"trusted_proxies: ["+entry+"]\n")
		if err == nil || !strings.Contains(err.Error(), "trusted_proxies: ") || !strings.Contains(err.Error(), says) {
			t.Errorf("%s: %v", entry, err)
		}
	}
}

// The sources of lyrics: all by default, else these in this order, each once.
func TestLoadLyricsSources(t *testing.T) {
	const folders = "inbox: /a/in\nlibrary: /a/lib\ntrash: /a/trash\n"
	got, err := load(t, folders)
	if err != nil || !slices.Equal(got.LyricsSources, model.LyricSources) {
		t.Errorf("%v %v", got.LyricsSources, err)
	}
	got, err = load(t, folders+"lyrics_sources: [unison, lrclib]\n")
	if err != nil || !slices.Equal(got.LyricsSources, []model.LyricSource{model.SourceUnison, model.SourceLRCLIB}) {
		t.Errorf("%v %v", got.LyricsSources, err)
	}
	for _, text := range []string{"lyrics_sources: [kugou]\n", "lyrics_sources: [lrclib, lrclib]\n"} {
		if _, err := load(t, folders+text); err == nil {
			t.Errorf("%q is taken", text)
		}
	}
}

// The folder of artist pictures is one Kontor writes to: it counts only when
// set, and may not overlap another (C-02).
func TestArtistImages(t *testing.T) {
	root := t.TempDir()
	folders := "inbox: " + root + "/in\nlibrary: " + root + "/lib\ntrash: " + root + "/trash\n"

	set, err := load(t, folders)
	if err != nil || set.Folders()[model.RootArtists] != "" {
		t.Errorf("unset: %q, %v", set.Folders()[model.RootArtists], err)
	}
	set, err = load(t, folders+"artist_images: "+root+"/faces\n")
	if err != nil || set.Folders()[model.RootArtists] != root+"/faces" {
		t.Errorf("set: %q, %v", set.Folders()[model.RootArtists], err)
	}
	for _, bad := range []string{root + "/lib", root + "/lib/faces", "faces"} {
		if _, err := load(t, folders+"artist_images: "+bad+"\n"); err == nil {
			t.Errorf("%s: taken", bad)
		}
	}
}
