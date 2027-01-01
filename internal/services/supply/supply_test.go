package supply_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"kontor/internal/drivers/forge"
	"kontor/internal/drivers/plugin"
	"kontor/internal/repos"
	"kontor/internal/services/supply"
	"kontor/internal/testkit"
)

const (
	key      = "q8Zt3vXbN1mKc7RyLw5Hs0UeJf2GdPaT+oi="
	otherKey = "w5Hs0UeJf2GdPaT+oi=q8Zt3vXbN1mKc7RyL"
	patience = time.Minute
)

func TestMain(m *testing.M) {
	plugin.Confine()
	os.Exit(m.Run())
}

// kept is a store in memory.
type kept struct {
	mu  sync.Mutex
	all map[string][]byte
}

func (k *kept) All() (map[string][]byte, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	out := map[string][]byte{}
	for name, sealed := range k.all {
		out[name] = sealed
	}
	return out, nil
}

func (k *kept) Put(some map[string][]byte) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	for name, sealed := range some {
		k.all[name] = sealed
	}
	return nil
}

// resting are plugins that never work; their versions are read from the files.
type resting struct {
	dir   string
	still error
	mu    sync.Mutex // as in fetch: no version is asked while a folder is swapped
}

func (r *resting) Still(_ context.Context, work func() error) error {
	if r.still != nil {
		return r.still
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return work()
}
func (r *resting) Reload() {}
func (r *resting) Versions() map[string]string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := map[string]string{}
	found, _ := plugin.Find(r.dir)
	for _, p := range found {
		about, _ := p.Describe(context.Background())
		out[p.Name] = about.Version
	}
	return out
}

// server is a Gitea with one repository.
type server struct {
	*httptest.Server
	mu       sync.Mutex
	files    map[string][]byte // "tag/name"
	tags     []string          // the newest first
	token    string            // the access that is taken
	renewals int
	seen     []string            // what proved who asks
	before   func(*http.Request) // each answer
}

func newServer(t *testing.T) *server {
	t.Helper()
	s := &server{files: map[string][]byte{}, token: "tok"}
	s.Server = httptest.NewServer(http.HandlerFunc(s.answer))
	t.Cleanup(s.Close)
	return s
}

func (s *server) answer(w http.ResponseWriter, r *http.Request) {
	if s.before != nil {
		s.before(r)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seen = append(s.seen, r.Header.Get("Authorization"))
	if r.URL.Path == "/login/oauth/access_token" {
		s.renewals++
		s.token = fmt.Sprintf("access%d", s.renewals)
		w.Header().Set("Content-Type", "application/json")
		// Nearly over from the start, so each use renews it.
		_, _ = fmt.Fprintf(w, `{"access_token":%q,"refresh_token":"r%d","expires_in":60}`, s.token, s.renewals)
		return
	}
	if r.Header.Get("Authorization") != "Bearer "+s.token {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if name, ok := strings.CutPrefix(r.URL.Path, "/me/plugins/releases/download/"); ok && s.files[name] != nil {
		_, _ = w.Write(s.files[name])
		return
	}

	var list []string
	for i, tag := range s.tags {
		var assets []string
		for file := range s.files {
			if name, ok := strings.CutPrefix(file, tag+"/"); ok {
				assets = append(assets, fmt.Sprintf(`{"name":%q}`, name))
			}
		}
		when := time.Date(2027, 1, 31-i, 0, 0, 0, 0, time.UTC).Format(time.RFC3339)
		list = append(list, fmt.Sprintf(`{"tag_name":%q,"published_at":%q,"assets":[%s]}`, tag, when, strings.Join(assets, ",")))
	}
	_, _ = fmt.Fprintf(w, "[%s]", strings.Join(list, ","))
}

// release adds a package with a plugin that says this name and version.
func (s *server) release(t *testing.T, name, version, saysName, saysVersion string) {
	t.Helper()
	script := fmt.Sprintf(`#!/bin/sh
read -r line
id=$(printf '%%s' "$line" | sed 's/.*"id":"\([^"]*\)".*/\1/')
printf '{"id":"%%s","done":{"name":"%s","version":"%s","protocol":1,"capabilities":["search"]}}\n' "$id"
`, saysName, saysVersion)
	out := &bytes.Buffer{}
	zipped := gzip.NewWriter(out)
	archive := tar.NewWriter(zipped)
	for file, text := range map[string]string{"plugin.yaml": "command: [./run]\n", "run": script} {
		if err := archive.WriteHeader(&tar.Header{Name: file, Size: int64(len(text)), Mode: 0o755}); err != nil {
			t.Fatal(err)
		}
		if _, err := archive.Write([]byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(archive.Close(), zipped.Close()); err != nil {
		t.Fatal(err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	tag, file := name+"-v"+version, fmt.Sprintf("%s_%s_linux_amd64.tar.gz", name, version)
	s.tags = append([]string{tag}, s.tags...)
	s.files[tag+"/"+file] = out.Bytes()
	s.files[tag+"/"+file+".sha256"] = fmt.Appendf(nil, "%x  %s\n", sha256.Sum256(out.Bytes()), file)
}

type bench struct {
	*supply.Service
	server  *server
	store   *kept
	plugins *resting
	dir     string
	now     time.Time
}

func newBench(t *testing.T) *bench {
	t.Helper()
	dir := t.TempDir()
	b := &bench{server: newServer(t), store: &kept{all: map[string][]byte{}}, plugins: &resting{dir: dir}, dir: dir, now: time.Now()}
	b.Service = supply.New(supply.Parts{Store: b.store, Secret: key, Dir: dir, Plugins: b.plugins, Arch: "amd64", Now: func() time.Time { return b.now }})
	ctx, stop := context.WithCancel(context.Background())
	ended := make(chan struct{})
	go func() { b.Serve(ctx); close(ended) }()
	t.Cleanup(func() { stop(); <-ended })
	return b
}

func (b *bench) named(t *testing.T) *bench {
	t.Helper()
	if err := b.Save(supply.Source{Kind: forge.Gitea, Address: b.server.URL + "/me/plugins", How: supply.Token, Token: "tok"}); err != nil {
		t.Fatal(err)
	}
	return b
}

func (b *bench) view(t *testing.T) supply.View {
	t.Helper()
	view, err := b.View()
	if err != nil {
		t.Fatal(err)
	}
	return view
}

// ended waits for the job and returns it.
func (b *bench) ended(t *testing.T) supply.Job {
	t.Helper()
	for end := time.Now().Add(patience); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if job := b.view(t).Job; !job.Busy() {
			return job
		}
	}
	t.Fatal("the job does not end")
	return supply.Job{}
}

func (b *bench) install(t *testing.T, name string) supply.Job {
	t.Helper()
	if err := b.Look(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := b.Install(name); err != nil {
		t.Fatal(err)
	}
	return b.ended(t)
}

func TestInstallUpdateAndBack(t *testing.T) {
	b := newBench(t).named(t)
	b.server.release(t, "one", "1.9", "one", "1.9")
	if job := b.install(t, "one"); job.State != supply.Done {
		t.Fatalf("%+v", job)
	}
	if b.News() != 0 || b.view(t).Before["one"] {
		t.Error("the version in place is news, or has one before it")
	}

	b.server.release(t, "one", "1.10", "one", "1.10")
	b.server.release(t, "two", "1", "two", "1") // not in place: an offer, no news
	if err := b.Look(context.Background()); err != nil {
		t.Fatal(err)
	}
	view := b.view(t)
	if b.News() != 1 || len(view.Offers) != 2 || view.Offers[0] != (supply.Offer{Name: "one", Version: "1.10", There: "1.9", Newer: true}) {
		t.Errorf("%d %+v", b.News(), view.Offers)
	}
	if job := b.install(t, "one"); job.State != supply.Done || b.plugins.Versions()["one"] != "1.10" {
		t.Fatalf("%+v", job)
	}
	if err := b.Back("one"); err != nil {
		t.Fatal(err)
	}
	if job := b.ended(t); job.State != supply.Done || b.plugins.Versions()["one"] != "1.9" {
		t.Errorf("%+v %v", job, b.plugins.Versions())
	}
}

// Whatever fails, the plugin in place stays and nothing is left beside it.
func TestInstallFails(t *testing.T) {
	last := func(s *server) string { return s.tags[0] + "/one_2_linux_amd64.tar.gz" }
	for name, c := range map[string]struct {
		spoil func(*testing.T, *bench)
		want  error
	}{
		"other content": {func(_ *testing.T, b *bench) { b.server.files[last(b.server)] = []byte("other") }, supply.ErrSum},
		"sum of another file": {func(_ *testing.T, b *bench) {
			sum := b.server.files[last(b.server)+".sha256"]
			b.server.files[last(b.server)+".sha256"] = bytes.Replace(sum, []byte("one_2"), []byte("one_1"), 1)
		}, supply.ErrSum},
		"no sum": {func(_ *testing.T, b *bench) { b.server.files[last(b.server)+".sha256"] = []byte("\n") }, supply.ErrSum},
		"no package": {func(_ *testing.T, b *bench) {
			data := []byte("no gzip")
			b.server.files[last(b.server)] = data
			b.server.files[last(b.server)+".sha256"] = fmt.Appendf(nil, "%x  one_2_linux_amd64.tar.gz", sha256.Sum256(data))
		}, plugin.ErrPackage},
		"plugins never rest": {func(_ *testing.T, b *bench) { b.plugins.still = context.DeadlineExceeded }, context.DeadlineExceeded},
	} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t).named(t)
			b.server.release(t, "one", "1", "one", "1")
			if job := b.install(t, "one"); job.State != supply.Done {
				t.Fatalf("%+v", job)
			}
			b.server.release(t, "one", "2", "one", "2")
			c.spoil(t, b)
			if job := b.install(t, "one"); job.State != supply.Failed || !strings.Contains(job.Why, c.want.Error()) {
				t.Errorf("%+v, want %v", job, c.want)
			}
			b.wantOld(t)
		})
	}
}

func (b *bench) wantOld(t *testing.T) {
	t.Helper()
	if got := b.plugins.Versions(); got["one"] != "1" || len(got) != 1 {
		t.Errorf("in place: %v", got)
	}
	left, err := filepath.Glob(filepath.Join(b.dir, ".new", "*"))
	if err != nil || len(left) > 0 {
		t.Errorf("left: %v %v", left, err)
	}
}

func TestInstallRefusesOtherNames(t *testing.T) {
	for _, says := range [][2]string{{"else", "2"}, {"one", "3"}} {
		b := newBench(t).named(t)
		b.server.release(t, "one", "1", "one", "1")
		b.install(t, "one")
		b.server.release(t, "one", "2", says[0], says[1])
		if job := b.install(t, "one"); job.Why != supply.ErrOther.Error() {
			t.Errorf("%v: %+v", says, job)
		}
		b.wantOld(t)
	}
}

// A package without a checksum, or for other machines, is none; the release
// before counts then.
func TestOffers(t *testing.T) {
	b := newBench(t).named(t)
	b.server.release(t, "one", "1", "one", "1")
	b.server.release(t, "one", "2", "one", "2")
	delete(b.server.files, "one-v2/one_2_linux_amd64.tar.gz.sha256")
	b.server.files["one-v2/one_2_linux_arm64.tar.gz"] = []byte("x")
	b.server.files["one-v2/one_2_linux_arm64.tar.gz.sha256"] = []byte("x")
	if err := b.Look(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := b.view(t).Offers; len(got) != 1 || got[0].Version != "1" {
		t.Errorf("%+v", got)
	}
	if err := b.Install("gone"); !errors.Is(err, supply.ErrNoOffer) {
		t.Errorf("%v", err)
	}
}

func TestSourceKeepsSecrets(t *testing.T) {
	b := newBench(t).named(t)
	for name, sealed := range b.store.all {
		if bytes.Contains(sealed, []byte("tok")) || bytes.Contains(sealed, []byte("plugins")) {
			t.Errorf("%s is readable: %q", name, sealed)
		}
	}
	view := b.view(t)
	if !view.HasToken || view.Source.Token != "" || !view.Plain {
		t.Errorf("%+v", view)
	}

	same := supply.Source{Kind: forge.Gitea, Address: b.server.URL + "/me/plugins/", How: supply.Token}
	if err := b.Save(same); err != nil || !b.view(t).HasToken {
		t.Errorf("the same repository loses its token: %v", err)
	}
	same.Address = "https://elsewhere.example/me/plugins"
	if err := b.Save(same); err != nil || b.view(t).HasToken {
		t.Errorf("another server gets the token: %v", err)
	}
	if err := b.Forget(); err != nil || b.view(t).Named {
		t.Errorf("after forgetting: %v", err)
	}
	if err := b.Look(context.Background()); err != nil {
		t.Errorf("without a source: %v", err)
	}
}

func TestSourceWithoutKey(t *testing.T) {
	b := newBench(t).named(t)
	for _, secret := range []string{"", otherKey} {
		service := supply.New(supply.Parts{Store: b.store, Secret: secret, Dir: b.dir, Plugins: b.plugins, Arch: "amd64"})
		view, err := service.View()
		if err != nil || !view.Lost || view.CanKeep != (secret != "") {
			t.Errorf("%q: %+v %v", secret, view, err)
		}
		err = service.Save(supply.Source{Kind: forge.Gitea, Address: "https://h/a/b", How: supply.Open})
		if (err == nil) != (secret != "") {
			t.Errorf("%q: save: %v", secret, err)
		}
	}
}

func TestSignIn(t *testing.T) {
	b := newBench(t)
	source := supply.Source{Kind: forge.Gitea, Address: b.server.URL + "/me/plugins", How: supply.SignIn}
	if err := b.Save(source); !errors.Is(err, supply.ErrNoClient) {
		t.Errorf("without a client: %v", err)
	}
	source.ClientID, source.Secret = "id", "s"
	if err := b.Save(source); err != nil {
		t.Fatal(err)
	}
	begin := func() string {
		to, err := b.Begin("https://kontor/back")
		if err != nil {
			t.Fatal(err)
		}
		_, state, _ := strings.Cut(to, "state=")
		return state
	}

	for name, end := range map[string]func(state string) error{
		"another state": func(string) error { return b.End(context.Background(), "x", "code") },
		"no state":      func(string) error { return b.End(context.Background(), "", "code") },
		"no code":       func(state string) error { return b.End(context.Background(), state, "") },
		"too late": func(state string) error {
			b.now = b.now.Add(time.Hour)
			return b.End(context.Background(), state, "code")
		},
	} {
		if err := end(begin()); !errors.Is(err, supply.ErrStale) {
			t.Errorf("%s: %v", name, err)
		}
	}

	state := begin()
	if err := b.End(context.Background(), state, "code"); err != nil || !b.view(t).SignedIn {
		t.Fatalf("%v", err)
	}
	if err := b.End(context.Background(), state, "code"); !errors.Is(err, supply.ErrStale) {
		t.Errorf("a second time: %v", err)
	}

	// The access is over at once: each look renews it and keeps the new one.
	for range 2 {
		if err := b.Look(context.Background()); err != nil {
			t.Error(err)
		}
	}
	if b.server.renewals != 3 {
		t.Errorf("%d answers of the sign-in", b.server.renewals)
	}
}

// The store in the database takes the source beside the keys of services.
func TestStoreInDatabase(t *testing.T) {
	store := repos.NewSecrets(testkit.Database(t))
	service := supply.New(supply.Parts{Store: store, Secret: key, Dir: t.TempDir(), Plugins: &resting{}, Arch: "amd64"})
	if err := service.Save(supply.Source{Kind: forge.GitHub, Address: "https://github.com/a/b", How: supply.Open}); err != nil {
		t.Fatal(err)
	}
	if view, err := service.View(); err != nil || view.Source.Address != "https://github.com/a/b" || view.Plain {
		t.Errorf("%+v %v", view, err)
	}
	if err := service.Forget(); err != nil {
		t.Error(err)
	}
}
