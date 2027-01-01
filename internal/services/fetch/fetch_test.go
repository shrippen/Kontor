package fetch_test

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"kontor/internal/checks"
	"kontor/internal/crypto"
	"kontor/internal/db"
	"kontor/internal/files"
	"kontor/internal/files/apply"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/paths"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/fetch"
	"kontor/internal/settings"
	"kontor/internal/testkit"
)

const (
	key      = "q8Zt3vXbN1mKc7RyLw5Hs0UeJf2GdPaT+oi="
	otherKey = "w5Hs0UeJf2GdPaT+oi=q8Zt3vXbN1mKc7RyL"
	session  = "SESSION-hunter2-abcdef"
	password = "PASSWORD-hunter2-ghijkl"
	fog      = `{"ref":"album/1","title":"fog","artist":"ANN","tracks":2,"quality":"lossless"}`
)

// patience is long: tags are read by WebAssembly, slow under -race.
const patience = 2 * time.Minute

// script is a plugin: it logs each request, answers search from the file
// releases, fetches the folder music, fails with the file fail and hangs
// while there is a file wait. The file query ends the address of a sign-in,
// the file source is the address of the album.
const script = `read -r line
printf '%s\n' "$line" >> "$HOME/requests"
id=$(printf '%s' "$line" | sed 's/.*"id":"\([^"]*\)".*/\1/')
case $line in
*'"cmd":"describe"'*)
  printf '{"id":"%s","done":{"name":"fake","version":"1.0","protocol":1,"capabilities":["auth","search","fetch"],"fields":[{"key":"client","label":"Client","secret":false},{"key":"pass","label":"Pass"}]}}\n' "$id" ;;
*'"cmd":"auth"'*)
  printf '{"id":"%s","prompt":{"url":"https://example.org/link%s","code":"ABCD"}}\n' "$id" "$(cat query)"
  while [ -f wait ]; do sleep 0.05; done
  printf '{"id":"%s","done":{"session":"SESSION-hunter2-abcdef"}}\n' "$id" ;;
*'"cmd":"search"'*)
  printf '{"id":"%s","done":{"releases":[%s]}}\n' "$id" "$(cat releases)" ;;
*'"cmd":"fetch"'*)
  dir=$(printf '%s' "$line" | sed 's/.*"dir":"\([^"]*\)".*/\1/')
  if [ -f fail ]; then
    cat fail >&2
    printf '{"id":"%s","error":"%s"}\n' "$id" "$(cat fail)"
    exit 1
  fi
  cp -R music/. "$dir"
  printf '{"id":"%s","progress":{"done":1,"total":2}}\n' "$id"
  while [ -f wait ]; do sleep 0.05; done
  printf '{"id":"%s","done":{"files":2,"source_url":"%s"}}\n' "$id" "$(cat source)" ;;
esac
`

// rig is a service on temporary folders with fake plugins.
type rig struct {
	t       *testing.T
	folders files.Folders
	config  string
	db      *sql.DB
	s       *fetch.Service
	stop    func()
	keep    []string // folders no plugin may see
	naming  func()   // runs as a handover names its folder; may be nil
}

func newRig(t *testing.T, names ...string) *rig {
	t.Helper()
	r := &rig{t: t, folders: testkit.Folders(t), config: t.TempDir(), stop: func() {}}
	path := filepath.Join(r.config, "kontor.db")
	testkit.NewDatabase(t, path)
	d, err := db.Open(path)
	check(t, err)
	r.db = d
	t.Cleanup(func() {
		r.stop()
		d.Close()
	})
	for _, name := range names {
		r.write(name, "plugin.yaml", "command: [/bin/sh, run.sh]\n")
		r.write(name, "run.sh", script)
		r.write(name, "releases", fog)
		r.write(name, "source", "https://example.org/album/1")
		r.music(name, 2)
	}
	return r
}

func (r *rig) plugin(name string) string { return filepath.Join(r.config, "plugins", name) }

func (r *rig) write(plugin, file, text string) {
	r.t.Helper()
	check(r.t, os.MkdirAll(r.plugin(plugin), 0o755))
	check(r.t, os.WriteFile(filepath.Join(r.plugin(plugin), file), []byte(text), 0o644))
}

func (r *rig) remove(plugin, file string) {
	r.t.Helper()
	check(r.t, os.Remove(filepath.Join(r.plugin(plugin), file)))
}

// music is what a plugin fetches: n tracks and a cover.
func (r *rig) music(plugin string, n int) {
	r.t.Helper()
	dir := filepath.Join(r.plugin(plugin), "music")
	check(r.t, os.RemoveAll(dir))
	check(r.t, os.MkdirAll(dir, 0o755))
	for i := 1; i <= n; i++ {
		testkit.Audio(r.t, filepath.Join(dir, fmt.Sprintf("%02d.flac", i)), model.Tags{model.TagTrack: {fmt.Sprint(i)}})
	}
	check(r.t, os.WriteFile(filepath.Join(dir, "cover.jpg"), testkit.Cover(r.t), 0o644))
}

// wish orders the album of the tests.
func (r *rig) wish(quality model.Quality) {
	r.t.Helper()
	_, err := r.s.Queue("Ann", "Fog", quality)
	check(r.t, err)
}

// build makes a service that does not run yet.
func (r *rig) build(secret string, mode fetch.Mode) {
	r.t.Helper()
	writer := apply.ReadOnly
	if mode == fetch.Fetching {
		writer = apply.Writable
	}
	changes := change.New(repos.NewChanges(r.db), repos.NewMark(r.db), apply.New(r.folders, writer), r.folders)
	if mode == fetch.Fetching {
		check(r.t, (change.Libraries{model.MusicLibrary: changes}).Adopt(model.MusicLibrary))
	}
	rules, err := paths.New(settings.Paths{Rules: []settings.PathRule{{Path: "$albumartist/$album/$title"}},
		Replace: []settings.Replacement{{Find: `[<>:"\?\*\|]`, Put: "_"}}})
	check(r.t, err)
	name := func(first, second, end string) string {
		if r.naming != nil {
			r.naming()
		}
		return rules.Name(first, second, end)
	}
	r.s = fetch.New(fetch.Parts{
		Downloads: repos.NewDownloads(r.db), Plugins: repos.NewPlugins(r.db), Albums: repos.NewAlbums(r.db),
		Matches: repos.NewMatches(r.db), Changes: changes, Inbox: r.folders, Name: name, Dir: filepath.Join(r.config, "plugins"),
		Staging: filepath.Join(r.config, "staging"), Secret: secret, Mode: mode, Keep: r.keep,
	})
}

// start runs a service and waits until it has read the plugins.
func (r *rig) start(secret string, mode fetch.Mode) {
	r.t.Helper()
	r.stop()
	r.build(secret, mode)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		r.s.Serve(ctx)
	}()
	r.stop = func() {
		cancel()
		<-done
	}
	r.until("plugins read", func(v fetch.View) bool { return !v.Loading && len(v.Plugins) > 0 })
}

func (r *rig) view() fetch.View {
	r.t.Helper()
	v, err := r.s.View()
	check(r.t, err)
	return v
}

func (r *rig) until(what string, holds func(fetch.View) bool) fetch.View {
	r.t.Helper()
	for end := time.Now().Add(patience); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if v := r.view(); holds(v) {
			return v
		}
	}
	r.t.Fatalf("waited in vain for %s: %+v", what, r.view())
	return fetch.View{}
}

// ended waits for the newest download to end or be held.
func (r *rig) ended(state model.DownloadState) fetch.Item {
	r.t.Helper()
	v := r.until(string(state), func(v fetch.View) bool { return len(v.Queue) == 0 && len(v.Held)+len(v.Past) > 0 })
	all := append(slices.Clone(v.Held), v.Past...)
	slices.SortFunc(all, func(a, b fetch.Item) int { return int(b.ID - a.ID) })
	if all[0].State != state {
		r.t.Fatalf("state %s, want %s: %+v", all[0].State, state, all[0].Note)
	}
	return all[0]
}

func (r *rig) inbox(rel ...string) string {
	return filepath.Join(append([]string{r.folders[model.RootInbox], "auto"}, rel...)...)
}

// loading waits until the plugin has put all its files: it reports progress
// only then.
func (r *rig) loading() {
	r.t.Helper()
	r.until("files", func(v fetch.View) bool {
		return len(v.Queue) == 1 && v.Queue[0].State == model.DownloadRunning && v.Queue[0].Done > 0
	})
}

func (r *rig) queue() {
	r.t.Helper()
	r.wish("")
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func there(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func kinds(item fetch.Item) []model.FlawKind {
	var out []model.FlawKind
	for _, flaw := range item.Note.Reasons {
		out = append(out, flaw.Kind)
	}
	return out
}

func TestSearchToInbox(t *testing.T) {
	r := newRig(t, "one")
	r.start("", fetch.Fetching)
	check(t, r.s.Search("Ann", "Fog"))
	v := r.until("hits", func(v fetch.View) bool { return !v.Search.Running && len(v.Search.Hits) == 1 })
	if err := r.s.Take(v.Search.ID-1, 0); !errors.Is(err, fetch.ErrNoHit) {
		t.Error("a hit of an old search:", err)
	}
	check(t, r.s.Take(v.Search.ID, 0))

	got := r.ended(model.DownloadDone)
	if got.Folder != "auto/ANN - fog" {
		t.Fatal(got.Folder)
	}
	for _, name := range []string{"01.flac", "02.flac", "cover.jpg"} {
		if !there(r.inbox("ANN - fog", name)) {
			t.Error("not in the inbox:", name)
		}
	}
	sources, err := repos.NewMatches(r.db).Sources()
	check(t, err)
	if sources["ANN - fog"] != "https://example.org/album/1" {
		t.Error("source:", sources)
	}
	if there(filepath.Join(r.config, "staging", "1")) {
		t.Error("staging stays")
	}

	// The name is taken now.
	r.queue()
	if got := r.ended(model.DownloadDone); got.Folder != "auto/Ann - Fog" {
		t.Error(got.Folder)
	}
	r.queue()
	if got := r.ended(model.DownloadDone); got.Folder != "auto/Ann - Fog (2)" {
		t.Error(got.Folder)
	}
}

// An address is searched for; the hit gives the names.
func TestAddress(t *testing.T) {
	r := newRig(t, "one")
	r.start("", fetch.Fetching)
	if err := r.s.Address("file:///etc/passwd"); !errors.Is(err, fetch.ErrAddress) {
		t.Error(err)
	}
	check(t, r.s.Address("https://example.org/a"))
	if got := r.ended(model.DownloadDone); got.Folder != "auto/ANN - fog" {
		t.Error(got.Folder)
	}
	asked, err := os.ReadFile(filepath.Join(r.plugin("one"), "data", "requests"))
	check(t, err)
	if !bytes.Contains(asked, []byte(`"url":"https://example.org/a"`)) {
		t.Errorf("%s", asked)
	}
}

func TestTooFewTracks(t *testing.T) {
	r := newRig(t, "one")
	r.music("one", 1)
	r.start("", fetch.Fetching)
	r.queue()
	got := r.ended(model.DownloadHeld)
	want := model.Flaw{Kind: model.FlawCount, Plugin: "one", Number: 1, Expected: 2}
	if len(got.Note.Reasons) != 1 || got.Note.Reasons[0] != want || !got.CanHand || there(r.inbox()) {
		t.Fatalf("%+v", got)
	}

	check(t, r.s.Hand(got.ID))
	r.ended(model.DownloadDone)
	if !there(r.inbox("Ann - Fog", "01.flac")) {
		t.Error("not handed over")
	}
}

// A link could bring a file of Kontor's own into the inbox.
func TestLinkIsHeld(t *testing.T) {
	r := newRig(t, "one")
	link := filepath.Join(r.plugin("one"), "music", "02.flac")
	check(t, os.Remove(link))
	check(t, os.Symlink(filepath.Join(r.config, "kontor.db"), link))
	r.start("", fetch.Fetching)
	r.queue()
	got := r.ended(model.DownloadHeld)
	if !slices.Equal(kinds(got), []model.FlawKind{model.FlawOdd}) || got.CanHand {
		t.Fatalf("%+v", got)
	}
	if err := r.s.Hand(got.ID); !errors.Is(err, fetch.ErrNotNow) || there(r.inbox()) {
		t.Error("handed over:", err)
	}

	// Held is stored a moment before the run is over; until then it is the run that
	// removes the folder.
	check(t, r.s.Delete(got.ID))
	r.until("the end of its files", func(v fetch.View) bool {
		return len(v.Held) == 0 && !there(filepath.Join(r.config, "staging", "1"))
	})
}

func TestNextPlugin(t *testing.T) {
	r := newRig(t, "a", "b")
	r.write("a", "fail", "no luck")
	r.start("", fetch.Fetching)
	r.queue()
	got := r.ended(model.DownloadDone)
	reasons := got.Note.Reasons
	if len(reasons) != 1 || reasons[0].Plugin != "a" || !strings.Contains(reasons[0].Text, "no luck") {
		t.Fatalf("%+v", reasons)
	}

	// The owner's order decides who is asked first.
	check(t, r.s.Move("b", fetch.Up))
	r.queue()
	if got := r.ended(model.DownloadDone); len(got.Note.Reasons) != 0 {
		t.Errorf("%+v", got.Note.Reasons)
	}
}

// A failed check keeps its files while no later plugin loads any.
func TestHeldThenNoHit(t *testing.T) {
	r := newRig(t, "a", "b")
	r.music("a", 1)
	r.write("b", "releases", `{"ref":"x","title":"Other","artist":"Ann"}`)
	r.start("", fetch.Fetching)
	r.queue()
	got := r.ended(model.DownloadHeld)
	if !slices.Equal(kinds(got), []model.FlawKind{model.FlawCount, model.FlawNoHit}) || !there(filepath.Join(r.config, "staging", "1", "01.flac")) {
		t.Fatalf("%+v", got.Note)
	}
}

func TestPauseResume(t *testing.T) {
	r := newRig(t, "one")
	r.write("one", "wait", "")
	r.start("", fetch.Fetching)
	r.queue()
	r.loading()
	check(t, r.s.Pause(1))
	v := r.view()
	if len(v.Queue) != 1 || v.Queue[0].State != model.DownloadPaused {
		t.Fatalf("%+v", v.Queue)
	}

	r.remove("one", "wait")
	time.Sleep(200 * time.Millisecond)
	if there(r.inbox()) {
		t.Fatal("a paused download went on")
	}
	check(t, r.s.Resume(1))
	r.ended(model.DownloadDone)
}

func TestDeleteRunning(t *testing.T) {
	r := newRig(t, "one")
	r.write("one", "wait", "")
	r.start("", fetch.Fetching)
	r.queue()
	r.loading()
	check(t, r.s.Delete(1))
	r.until("gone", func(fetch.View) bool { return !there(filepath.Join(r.config, "staging", "1")) })
}

func TestRestart(t *testing.T) {
	r := newRig(t, "one")
	r.write("one", "wait", "")
	r.start("", fetch.Fetching)
	r.queue()
	r.loading()
	r.stop()
	r.stop = func() {}
	d, err := repos.NewDownloads(r.db).Get(1)
	check(t, err)
	if d.State != model.DownloadRunning {
		t.Fatal(d.State)
	}

	r.remove("one", "wait")
	r.start("", fetch.Fetching)
	r.ended(model.DownloadDone)
}

func TestAlreadyThere(t *testing.T) {
	r := newRig(t, "one")
	lib := filepath.Join(r.folders[model.RootLibrary], "Ann/Fog")
	for i := 1; i <= 2; i++ {
		testkit.Audio(t, filepath.Join(lib, fmt.Sprintf("%d.flac", i)), model.Tags{model.TagAlbum: {"Fog"}, model.TagAlbumArtist: {"Ann"}})
	}
	folder, err := scan.Folder(r.folders, model.Place{Root: model.RootLibrary, Rel: "Ann/Fog"})
	check(t, err)
	check(t, repos.NewAlbums(r.db).Put([]model.Entry{checks.Entry(folder)}))
	r.start("", fetch.Fetching)
	r.queue()
	got := r.ended(model.DownloadFailed)
	if got.Have != "Ann/Fog" || there(r.inbox()) {
		t.Fatalf("%+v", got)
	}

	check(t, r.s.Anyway(got.ID))
	r.ended(model.DownloadDone)

	// Offered in hi-res, but only a CD is wished for.
	r.write("one", "releases", strings.Replace(fog, "lossless", "hires", 1))
	r.wish(model.QualityLossless)
	if got := r.ended(model.DownloadFailed); got.Have != "Ann/Fog" {
		t.Errorf("%+v", got)
	}
}

// An album under its English name is there also when it is sought under the
// one its release credits (artist_language).
func TestAlreadyThereCredited(t *testing.T) {
	const original = "久石譲"
	r := newRig(t, "one")
	r.write("one", "releases", strings.Replace(fog, `"ANN"`, `"`+original+`"`, 1))
	lib := filepath.Join(r.folders[model.RootLibrary], "Joe Hisaishi/Fog")
	for i := 1; i <= 2; i++ {
		testkit.Audio(t, filepath.Join(lib, fmt.Sprintf("%d.flac", i)), model.Tags{model.TagAlbum: {"Fog"},
			model.TagAlbumArtist: {"Joe Hisaishi"}, model.TagAlbumArtistCredit: {original}})
	}
	folder, err := scan.Folder(r.folders, model.Place{Root: model.RootLibrary, Rel: "Joe Hisaishi/Fog"})
	check(t, err)
	check(t, repos.NewAlbums(r.db).Put([]model.Entry{checks.Entry(folder)}))
	r.start("", fetch.Fetching)

	_, err = r.s.Queue(original, "Fog", model.QualityLossless)
	check(t, err)
	if got := r.ended(model.DownloadFailed); got.Have != "Joe Hisaishi/Fog" || there(r.inbox()) {
		t.Fatalf("%+v", got)
	}
}

// Tracks of one album may credit different names: each of them counts, in
// whatever order they are read.
func TestAlreadyThereMixedCredits(t *testing.T) {
	const original, english = "久石譲", "Joe Hisaishi"
	for name, credits := range map[string][]string{
		"original first": {original, original, english},
		"original last":  {english, original, original},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, "one")
			r.write("one", "releases", strings.Replace(fog, `"ANN"`, `"`+original+`"`, 1))
			lib := filepath.Join(r.folders[model.RootLibrary], english, "Fog")
			for i, credit := range credits {
				testkit.Audio(t, filepath.Join(lib, fmt.Sprintf("%d.flac", i+1)), model.Tags{model.TagAlbum: {"Fog"},
					model.TagAlbumArtist: {english}, model.TagAlbumArtistCredit: {credit}})
			}
			folder, err := scan.Folder(r.folders, model.Place{Root: model.RootLibrary, Rel: english + "/Fog"})
			check(t, err)
			check(t, repos.NewAlbums(r.db).Put([]model.Entry{checks.Entry(folder)}))
			r.start("", fetch.Fetching)

			_, err = r.s.Queue(original, "Fog", model.QualityLossless)
			check(t, err)
			if got := r.ended(model.DownloadFailed); got.Have != english+"/Fog" || there(r.inbox()) {
				t.Fatalf("%+v", got)
			}
		})
	}
}

func TestReadOnly(t *testing.T) {
	r := newRig(t, "one")
	r.start("", fetch.ReadOnly)
	r.queue()
	time.Sleep(200 * time.Millisecond)
	v := r.view()
	if !v.ReadOnly || len(v.Queue) != 1 || v.Queue[0].State != model.DownloadWaiting {
		t.Fatalf("%+v", v)
	}
	// Read-only no download starts: none counts as work.
	if open, err := r.s.Active(); err != nil || len(open) != 0 {
		t.Errorf("active: %v %v", open, err)
	}
}

func TestWithoutKey(t *testing.T) {
	for _, c := range []struct {
		secret string
		want   crypto.State
	}{{"", crypto.KeyMissing}, {"password", crypto.KeyWeak}} {
		r := newRig(t, "one")
		r.start(c.secret, fetch.Fetching)
		if r.view().Key != c.want {
			t.Error(r.view().Key)
		}
		if err := r.s.SignIn("one"); !errors.Is(err, fetch.ErrNoKey) {
			t.Error(err)
		}
		if err := r.s.Save("one", map[string]string{"pass": password}); !errors.Is(err, fetch.ErrNoKey) {
			t.Error(err)
		}
		r.queue()
		r.ended(model.DownloadDone)
	}
}

// logs collects what is logged; runs log beside the test.
type logs struct {
	mu   sync.Mutex
	text bytes.Buffer
}

func (l *logs) Write(data []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.Write(data)
}

func (l *logs) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.String()
}

// signIn saves the settings of the plugin and signs in.
func (r *rig) signIn() {
	r.t.Helper()
	check(r.t, r.s.Save("one", map[string]string{"client": "open-client", "pass": password}))
	check(r.t, r.s.SignIn("one"))
	r.until("signed in", func(v fetch.View) bool { return v.Plugins[0].SignedIn && v.Plugins[0].Login.State == fetch.LoginNone })
}

// A page links to the whole address of a sign-in: cut, it would lead nowhere.
func TestLongSignInAddress(t *testing.T) {
	r := newRig(t, "one")
	query := "?challenge=" + strings.Repeat("x", 600)
	r.write("one", "query", query)
	r.write("one", "wait", "")
	r.start(key, fetch.Fetching)
	check(t, r.s.SignIn("one"))
	v := r.until("the address", func(v fetch.View) bool { return v.Plugins[0].Login.URL != "" })
	if login := v.Plugins[0].Login; !login.Link || login.URL != "https://example.org/link"+query {
		t.Errorf("%+v", login)
	}
	// What is being signed in cannot be forgotten.
	if err := r.s.Forget("one"); !errors.Is(err, fetch.ErrNotNow) {
		t.Error(err)
	}
	r.remove("one", "wait")
	r.until("signed in", func(v fetch.View) bool { return v.Plugins[0].SignedIn })
}

// Forget removes the session and the settings, also without their key.
func TestForget(t *testing.T) {
	for _, secret := range []string{key, otherKey, ""} {
		r := newRig(t, "one")
		r.start(key, fetch.Fetching)
		r.signIn()
		r.stop()
		r.start(secret, fetch.Fetching)
		if !r.view().Plugins[0].Kept {
			t.Error("nothing to forget")
		}

		check(t, r.s.Forget("one"))
		if p := r.view().Plugins[0]; p.Kept || p.Locked || p.SignedIn || p.Fields[0].Set || p.Fields[1].Set {
			t.Errorf("%+v", p)
		}
	}
}

// No secret shows in the database, the page, a note or the log, even when
// the plugin prints it.
func TestSecretsStayHidden(t *testing.T) {
	var log logs
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(before) })

	r := newRig(t, "one")
	r.start(key, fetch.Fetching)
	r.signIn()
	// An empty secret keeps the stored one.
	check(t, r.s.Save("one", map[string]string{"client": "open-client", "pass": ""}))
	r.write("one", "fail", password+" "+session)
	r.queue()
	got := r.ended(model.DownloadFailed)
	if !strings.Contains(got.Note.Reasons[0].Text, "***") {
		t.Error(got.Note.Reasons[0].Text)
	}
	asked, err := os.ReadFile(filepath.Join(r.plugin("one"), "data", "requests"))
	check(t, err)
	last := asked[bytes.LastIndex(asked, []byte(`"cmd":"fetch"`)):]
	if !bytes.Contains(last, []byte(password)) || !bytes.Contains(last, []byte(session)) {
		t.Fatalf("the plugin did not get them: %s", last)
	}

	v := r.view()
	fields := v.Plugins[0].Fields
	if fields[0].Value != "open-client" || fields[1].Value != "" || !fields[1].Set {
		t.Errorf("%+v", fields)
	}
	r.stop()
	r.stop = func() {}
	shown := fmt.Sprintf("%+v", v) + log.String()
	stored, err := filepath.Glob(filepath.Join(r.config, "kontor.db*"))
	check(t, err)
	for _, path := range stored {
		data, err := os.ReadFile(path)
		check(t, err)
		shown += string(data)
	}
	if strings.Contains(shown, "hunter2") {
		t.Error("a secret shows")
	}

	// Another key opens nothing.
	r.remove("one", "fail")
	r.start(otherKey, fetch.Fetching)
	if v := r.view(); v.Key != crypto.KeyWrong || !v.Plugins[0].Locked || v.Plugins[0].SignedIn {
		t.Fatalf("%+v", v)
	}
	r.queue()
	if got := r.ended(model.DownloadFailed); !slices.Equal(kinds(got), []model.FlawKind{model.FlawKey}) {
		t.Errorf("%+v", got.Note)
	}
	// Signing in anew replaces what cannot be read.
	r.signIn()
	r.queue()
	r.ended(model.DownloadDone)
}
