package setup

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"kontor/internal/settings"
)

const plain = `inbox: /a/in
library: /a/lib
trash: /a/trash
sure: 90 # percent
`

// kept is a store in memory.
type kept map[string][]byte

func (k kept) All() (map[string][]byte, error) { return k, nil }
func (k kept) Put(sealed map[string][]byte) error {
	for name, text := range sealed {
		k[name] = text
		if len(text) == 0 {
			delete(k, name)
		}
	}
	return nil
}

var secret = newSecret()

func newSecret() string {
	key := make([]byte, 32)
	rand.Read(key)
	return base64.StdEncoding.EncodeToString(key)
}

// bench is a service on a kontor.yaml of its own.
type bench struct {
	*Service
	t      *testing.T
	store  kept
	again  int
	asked  int
	refuse error // what the password says
}

var names = []string{"KEY_A", "KEY_B"}

func newBench(t *testing.T, text string) *bench {
	t.Helper()
	b := &bench{t: t, store: kept{}}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, settings.FileName), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	env := func(name string) string { return map[string]string{"KEY_B": "from outside"}[name] }
	b.Service = New(Parts{Dir: dir, Store: b.store, Keys: NewRing(names, env, secret, b.store), Restart: func() { b.again++ }})
	// Each save keeps the version before under its second.
	at := time.Now()
	b.now = func() time.Time { at = at.Add(time.Second); return at }
	return b
}

func (b *bench) stage(pairs ...string) error {
	values := map[string]string{}
	for i := 0; i+1 < len(pairs); i += 2 {
		values[pairs[i]] = pairs[i+1]
	}
	return b.Stage(settings.Fields(), values, nil)
}

func (b *bench) must(err error) {
	b.t.Helper()
	if err != nil {
		b.t.Fatal(err)
	}
}

func (b *bench) planned() Plan {
	b.t.Helper()
	plan, err := b.Plan()
	b.must(err)
	return plan
}

func (b *bench) save() error {
	return b.Save(b.planned().Stamp, func() error { b.asked++; return b.refuse })
}

func (b *bench) holds(want string) {
	b.t.Helper()
	data, err := b.file()
	b.must(err)
	if string(data) != want {
		b.t.Errorf("kontor.yaml holds\n%s\nwant\n%s", data, want)
	}
}

// Changes are gathered, and saved at once with one restart.
func TestSave(t *testing.T) {
	b := newBench(t, plain)
	b.must(b.stage("sure", "95"))
	b.must(b.stage("report", "daily", "sure", "95"))
	b.holds(plain)
	if b.Count() != 2 || b.again != 0 {
		t.Error("count", b.Count(), "restarts", b.again)
	}
	var said []string
	for _, c := range b.planned().Changes {
		said = append(said, c.Path+": "+c.Was+" > "+c.Now)
	}
	if want := []string{"sure: 90 > 95", "report:  > daily"}; !slices.Equal(said, want) {
		t.Errorf("%q, want %q", said, want)
	}

	b.must(b.save())
	b.holds(strings.Replace(plain, "sure: 90", "sure: 95", 1) + "report: daily\n")
	if b.again != 1 || b.asked != 0 || b.Count() != 0 {
		t.Error("restarts", b.again, "asked", b.asked, "left", b.Count())
	}
	if trial, err := settings.Starting(b.dir); err != nil || !trial {
		t.Error("not on trial", err)
	}
	b.must(settings.TakeBack(b.dir, errors.New("no")))
	b.holds(plain)
}

// What weighs much asks for the password; a wrong one changes nothing.
func TestSaveGuarded(t *testing.T) {
	b := newBench(t, plain)
	b.must(b.stage("read_only", "false"))
	b.refuse = errors.New("wrong")
	if err := b.save(); !errors.Is(err, b.refuse) {
		t.Error(err)
	}
	b.holds(plain)
	if b.again != 0 || b.Count() != 1 {
		t.Error("restarts", b.again, "left", b.Count())
	}
	b.refuse = nil
	b.must(b.save())
	if b.asked != 2 || b.again != 1 {
		t.Error("asked", b.asked, "restarts", b.again)
	}
}

// Who may change where MusicBrainz is asked decides what the tags become.
func TestMusicBrainzGuarded(t *testing.T) {
	b := newBench(t, plain)
	b.must(b.stage("musicbrainz.url", "http://127.0.0.1:9/"))
	b.refuse = errors.New("wrong")
	if err := b.save(); !errors.Is(err, b.refuse) {
		t.Error("saved without the password:", err)
	}
	b.holds(plain)
}

// Nothing Kontor could not start with gets into the draft.
func TestStageRefused(t *testing.T) {
	b := newBench(t, plain)
	b.works = func(set settings.Settings) error {
		if set.Sure == 97 {
			return errors.New("no start")
		}
		return nil
	}
	for _, pairs := range [][]string{{"sure", "5"}, {"sure", "many"}, {"trash", "/a/lib/x"}, {"trash", ""}, {"sure", "97"}, {"concerts.latitude", "50"}, {"quiet_for", "1"}} {
		if err := b.stage(append(pairs, "report", "daily")...); !errors.Is(err, ErrRefused) {
			t.Errorf("%q: %v", pairs, err)
		}
	}
	if b.Count() != 0 {
		t.Error("the draft has", b.planned())
	}
}

// Going back to what the file holds is no change.
func TestStageBack(t *testing.T) {
	b := newBench(t, plain)
	b.must(b.stage("sure", "95", "concerts.latitude", "50.1", "concerts.longitude", "8.7", "concerts.radius_km", "30"))
	b.must(b.stage("sure", "90", "concerts.latitude", "", "concerts.longitude", ""))
	if b.Count() != 0 {
		t.Errorf("%+v", b.planned())
	}
}

// kontor.yaml was changed by hand since: where the draft is, nothing is saved;
// elsewhere both stand.
func TestSaveStale(t *testing.T) {
	b := newBench(t, plain)
	path := filepath.Join(b.dir, settings.FileName)
	b.must(b.stage("sure", "95"))
	b.must(os.WriteFile(path, []byte(plain+"tidy: true\n"), 0o600))
	stamp := b.planned().Stamp
	b.must(b.stage("report", "daily"))
	if err := b.Save(stamp, nil); !errors.Is(err, ErrOutdated) {
		t.Error("saved a draft nobody saw:", err)
	}
	b.must(os.WriteFile(path, []byte(strings.Replace(plain, "90", "92", 1)), 0o600))
	if err := b.save(); !errors.Is(err, ErrOutdated) {
		t.Error("saved over a change by hand:", err)
	}
	b.must(b.Drop("sure"))
	b.must(b.save())
	b.holds(strings.Replace(plain, "90", "92", 1) + "report: daily\n")
}

func TestLibraries(t *testing.T) {
	b := newBench(t, plain)
	b.must(b.AddLibrary(" Hörbücher ", "/b/lib-one", "/b/trash"))
	if err := b.AddLibrary("Hörbücher", "/c/lib-two", "/c/trash"); !errors.Is(err, ErrRefused) {
		t.Error("two of one name:", err)
	}
	plan := b.planned()
	if len(plan.Changes) != 1 || plan.Changes[0].Now != "Hörbücher" || !plan.Guarded() {
		t.Errorf("%+v", plan)
	}
	b.must(b.save())

	b.must(b.Stage(settings.BookFields(0), map[string]string{"libraries.0.audible": "us"}, nil))
	if plan := b.planned(); len(plan.Changes) != 1 || plan.Changes[0].Path != "libraries.0.audible" || plan.Guarded() {
		t.Errorf("%+v", plan)
	}
	if err := b.RemoveLibrary(1, ""); !errors.Is(err, ErrNoLibrary) {
		t.Error(err)
	}
	b.must(b.RemoveLibrary(0, "Hörbücher"))
	b.must(b.save())
	if set, err := b.Settings(); err != nil || len(set.Libraries) != 0 {
		t.Error(set.Libraries, err)
	}
}

// Keys are sealed in the store, never in the file, and count after a restart.
func TestKeys(t *testing.T) {
	b := newBench(t, plain)
	b.must(b.StageKey("KEY_A", " s3cret "))
	if !b.planned().Guarded() {
		t.Error("no password asked")
	}
	b.must(b.save())
	if b.asked != 1 || b.again != 1 || len(b.store["KEY_A"]) == 0 || strings.Contains(string(b.store["KEY_A"]), "s3cret") {
		t.Errorf("asked %d, restarts %d, stored %q", b.asked, b.again, b.store["KEY_A"])
	}
	b.holds(plain)
	if trial, _ := settings.Starting(b.dir); trial {
		t.Error("a key alone puts kontor.yaml on trial")
	}

	none := func(string) string { return "" }
	ring := NewRing(names, none, secret, b.store)
	if ring.Get("KEY_A") != "s3cret" || ring.from["KEY_A"] != FromStore {
		t.Errorf("%q from %s", ring.Get("KEY_A"), ring.from["KEY_A"])
	}
	// The environment goes before; another secret, or one key as another's, opens none.
	if got := NewRing(names, func(string) string { return "env" }, secret, b.store); got.Get("KEY_A") != "env" {
		t.Error("the stored key goes before the environment")
	}
	other := newSecret()
	if got := NewRing(names, none, other, b.store); got.Get("KEY_A") != "" || got.from["KEY_A"] != FromLost {
		t.Error("read with another secret")
	}
	b.store["KEY_B"] = b.store["KEY_A"]
	if got := NewRing(names, none, secret, b.store); got.Get("KEY_B") != "" {
		t.Error("a key passes for another")
	}

	b.keyring = ring
	b.must(b.StageKey("KEY_A", ""))
	b.must(b.save())
	if _, there := b.store["KEY_A"]; there {
		t.Error("the removed key is still there")
	}
}

func TestKeysRefused(t *testing.T) {
	b := newBench(t, plain)
	for name, value := range map[string]string{"KEY_C": "x", "KEY_A": "two\nlines", "KEY_B": strings.Repeat("x", maxKey+1)} {
		if err := b.StageKey(name, value); !errors.Is(err, ErrBadKey) {
			t.Errorf("%s: %v", name, err)
		}
	}
	b.keyring = NewRing(names, func(string) string { return "" }, "", b.store)
	if err := b.StageKey("KEY_A", "x"); !errors.Is(err, ErrNoKey) || b.CanKeep() {
		t.Error(err)
	}
}

// Two windows that save at the same moment: one of them is told.
func TestStageSectionAtOnce(t *testing.T) {
	for range 200 {
		b := newBench(t, plain+"artist_language:\n  default: script\n")
		have, err := b.Section(settings.ArtistsKey)
		b.must(err)

		start, results := make(chan struct{}), make(chan error)
		for _, value := range []string{"original", "en"} {
			go func() {
				<-start
				results <- b.StageSection(settings.ArtistsKey, "artist_language:\n  default: "+value+"\n", have.Stamp)
			}()
		}
		close(start)
		if a, b := <-results, <-results; !errors.Is(errors.Join(a, b), ErrOutdated) {
			t.Fatalf("an edit was lost without a word: %v, %v", a, b)
		}
	}
}

// The text of whole sections goes the same way, and only into its own.
func TestStageSection(t *testing.T) {
	b := newBench(t, plain+"artist_language:\n  default: script\n")
	have, err := b.Section(settings.ArtistsKey)
	b.must(err)
	if err := b.StageSection(settings.ArtistsKey, "artist_language:\n  default: original\nread_only: true\n", have.Stamp); err == nil {
		t.Error("another setting came along")
	}
	b.must(b.StageSection(settings.ArtistsKey, "artist_language:\r\n  default: original\r\n", have.Stamp))
	if err := b.StageSection(settings.ArtistsKey, have.Text, have.Stamp); !errors.Is(err, ErrOutdated) {
		t.Error("over an edit of another page:", err)
	}
	b.must(b.save())
	b.holds(plain + "artist_language:\n  default: original\n")
}
