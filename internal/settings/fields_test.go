package settings

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

// ownPages are the sections with a page of their own.
var ownPages = []string{PathsKey, TagsKey, ArtistsKey, LibrariesKey}

// Every setting has an entry on a page.
func TestFieldsCoverSettings(t *testing.T) {
	has := map[string]bool{}
	for _, field := range Fields() {
		has[field.Path] = true
	}
	var look func(kind reflect.Type, above string)
	look = func(kind reflect.Type, above string) {
		for i := range kind.NumField() {
			field := kind.Field(i)
			path := above + yamlName(field)
			below := field.Type
			if below.Kind() == reflect.Pointer {
				below = below.Elem()
			}
			switch {
			case above == "" && contains(ownPages, path):
			case has[path]:
			case below.Kind() == reflect.Struct && below.NumField() > 0 && yamlName(below.Field(0)) != "":
				look(below, path+".")
			default:
				t.Errorf("%s has no field", path)
			}
		}
	}
	look(reflect.TypeFor[Settings](), "")
}

func contains(in []string, one string) bool {
	for _, name := range in {
		if name == one {
			return true
		}
	}
	return false
}

const fullText = `# mine
inbox: /a/in
library: /a/lib # here
trash: /a/trash

# when sure
sure: 90 # percent
quiet_for: 45s
search_again: [24h, 72h]
check_hours: 01:00-05:30
lyrics_sources: [lrclib]
report: weekly
prefer_release:
  country: [DE, XW] # mine first
trusted_proxies: [172.18.0.2]
concerts:
  latitude: 50.1 # home
  longitude: 8.7
libraries:
  # the books
  - name: Hörbücher
    kind: audiobook
    library: /b/lib
    trash: /b/trash
    paths:
      rules: [{ path: $author/$title }]
`

// What a field shows, put back, is no change, whatever the setting.
func TestFieldsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	was, err := Check(dir, []byte(fullText))
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range append(Fields(), BookFields(0)...) {
		shown := was.Value(field.Path)
		now := patched(t, dir, field, shown)
		if got := now.Value(field.Path); got != shown {
			t.Errorf("%s: %q became %q", field.Path, shown, got)
		}
	}
	for path, want := range map[string]string{
		"quiet_for": "45s", "search_again": "24h, 72h", "check_hours": "01:00-05:30", "concerts.latitude": "50.1", "concerts.radius_km": "",
		"prefer_release.country": "DE, XW", "trusted_proxies": "172.18.0.2", "scan_every": "6h", "oidc.issuer": "", "libraries.0.name": "Hörbücher", "libraries.1.name": "",
	} {
		if got := was.Value(path); got != want {
			t.Errorf("%s: %q, want %q", path, got, want)
		}
	}
}

func patched(t *testing.T, dir string, field Field, value string) Settings {
	t.Helper()
	text := patch(t, fullText, field, value)
	set, err := Check(dir, []byte(text))
	if err != nil {
		t.Fatalf("%s = %q: %v\n%s", field.Path, value, err, text)
	}
	return set
}

// patch puts a value into a text as services/setup does.
func patch(t *testing.T, text string, field Field, value string) string {
	t.Helper()
	section, err := Put(RawSection([]byte(text), field.Key()), strings.Split(field.Path, "."), field.Node(value))
	if err != nil {
		t.Fatalf("%s: %v", field.Path, err)
	}
	out, err := Patch([]byte(text), Parts{field.Key(): section})
	if err != nil {
		t.Fatalf("%s: %v\n%s", field.Path, err, section)
	}
	return string(out)
}

func fieldAt(t *testing.T, path string) Field {
	t.Helper()
	for _, field := range append(Fields(), BookFields(0)...) {
		if field.Path == path {
			return field
		}
	}
	t.Fatal("no field", path)
	return Field{}
}

// A change touches its setting alone: comments and the rest stay.
func TestPatchKeepsRest(t *testing.T) {
	for _, c := range []struct{ path, value, was, now string }{
		{"sure", "95", "sure: 90 # percent", "sure: 95 # percent"},
		{"library", "/a/music: new", "library: /a/lib # here", "library: '/a/music: new' # here"},
		{"concerts.latitude", "51,5", "latitude: 50.1 # home", "latitude: 51.5 # home"},
		{"prefer_release.country", "GB, DE", "[DE, XW] # mine first", "[GB, DE] # mine first"},
		{"check_hours", "", "check_hours: 01:00-05:30", `check_hours: ""`},
		{"libraries.0.trash", "/c/trash", "trash: /b/trash", "trash: /c/trash"},
		{"report", "", "report: weekly\n", ""},
	} {
		got := patch(t, fullText, fieldAt(t, c.path), c.value)
		want := strings.Replace(fullText, c.was, c.now, 1)
		if c.path == "libraries.0.trash" {
			// The list is written anew, its comments stay.
			if !strings.Contains(got, c.now) || !strings.Contains(got, "# the books") {
				t.Errorf("%s:\n%s", c.path, got)
			}
			continue
		}
		if got != want {
			t.Errorf("%s:\n%s\nwant:\n%s", c.path, got, want)
		}
	}
}

// What is typed into a field stays in that field.
func TestPatchNotPast(t *testing.T) {
	for _, value := range []string{"/x\nread_only: true", "x: y", "# no", "[a", "&a", "*a", "!!int 3", "\"", "'", "- a", "null", "~", "true"} {
		text := patch(t, fullText, fieldAt(t, "navidrome"), value)
		if set, err := decodedFrom(strings.NewReader(text)); err == nil && (set.ReadOnly || set.Navidrome != value) {
			t.Errorf("%q became %q, read only %v", value, set.Navidrome, set.ReadOnly)
		}
	}
	// A number may be written as anything: then nothing is taken.
	for _, value := range []string{"90\nread_only: true", "90 #", "[1]", "{a: 1}", "&a 90", "*a"} {
		section, err := Put("", []string{"sure"}, fieldAt(t, "sure").Node(value))
		if err != nil {
			continue
		}
		text, err := Patch([]byte(fullText), Parts{"sure": section})
		if err != nil {
			continue
		}
		if set, err := decodedFrom(strings.NewReader(string(text))); err == nil && (set.ReadOnly || set.Sure != 90) {
			t.Errorf("%q: sure %v, read only %v", value, set.Sure, set.ReadOnly)
		}
	}
}

func TestNewBooks(t *testing.T) {
	entry, err := NewBooks("Kinder: klein", "/k/kids", "/k/trash")
	if err != nil {
		t.Fatal(err)
	}
	section, err := Put(RawSection([]byte(fullText), LibrariesKey), []string{LibrariesKey, "1"}, entry)
	if err != nil {
		t.Fatal(err)
	}
	text, err := Patch([]byte(fullText), Parts{LibrariesKey: section})
	if err != nil {
		t.Fatal(err)
	}
	set, err := Check(t.TempDir(), text)
	if err != nil {
		t.Fatal(err)
	}
	if got := set.Libraries[1]; got.Name != "Kinder: klein" || got.Library != "/k/kids" || got.Trash != "/k/trash" || len(got.Paths.Rules) != 2 {
		t.Errorf("%+v", got)
	}
	if !strings.Contains(string(text), "# the books") || set.Libraries[0].Name != "Hörbücher" {
		t.Errorf("the first library changed:\n%s", text)
	}
}

func TestTrial(t *testing.T) {
	dir := t.TempDir()
	put := func(name, text string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(text), 0o640); err != nil {
			t.Fatal(err)
		}
		return path
	}
	path, before := put(FileName, "new"), put("before", "old")
	trying := func(want bool) {
		t.Helper()
		if on, err := Starting(dir); err != nil || on != want {
			t.Fatalf("on trial: %v %v, want %v", on, err, want)
		}
	}
	holds := func(want string) {
		t.Helper()
		if data, err := os.ReadFile(path); err != nil || string(data) != want {
			t.Fatalf("holds %q %v, want %q", data, err, want)
		}
	}

	trying(false)
	if err := TryOut(dir, before); err != nil {
		t.Fatal(err)
	}
	trying(true)
	if err := Settle(dir); err != nil {
		t.Fatal(err)
	}
	trying(false)
	holds("new")

	// A start that ended without a word counts as failed, once.
	if err := TryOut(dir, before); err != nil {
		t.Fatal(err)
	}
	trying(true)
	trying(false)
	holds("old")
	if TakenBack(dir) == "" {
		t.Error("nobody is told")
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o640 {
		t.Error("the mode changed:", info.Mode(), err)
	}
	put(FileName, "by hand")
	trying(false)
	holds("by hand")
	if err := Settle(dir); err != nil || TakenBack(dir) == "" {
		t.Error("a start ends the word about it", err)
	}
	if err := Forget(dir); err != nil || TakenBack(dir) != "" {
		t.Error("still told", err)
	}
}

func TestShortTime(t *testing.T) {
	for d, want := range map[time.Duration]string{6 * time.Hour: "6h", 90 * time.Minute: "1h30m", 10 * time.Second: "10s", 0: "0s", 10 * time.Minute: "10m", time.Hour + 10*time.Second: "1h0m10s"} {
		if got := shortTime(d); got != want {
			t.Errorf("%v: %q, want %q", d, got, want)
		}
	}
}

// The rules of a new library are those kontor.yaml's example shows.
func TestNewBooksAsExample(t *testing.T) {
	example, err := os.ReadFile("../../kontor.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	// The libraries stand there commented out, up to the next empty line.
	_, block, found := strings.Cut(string(example), "\n# libraries:\n")
	block, _, _ = strings.Cut(block, "\n\n")
	var shown struct {
		Libraries []Library `yaml:"libraries"`
	}
	text := "libraries:\n" + strings.ReplaceAll("\n"+block, "\n# ", "\n")
	if err := yaml.Unmarshal([]byte(text), &shown); !found || err != nil || len(shown.Libraries) != 1 {
		t.Fatal(found, err, text)
	}

	node, err := NewBooks("a", "/a", "/b")
	if err != nil {
		t.Fatal(err)
	}
	var made Library
	if err := node.Decode(&made); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(made.Paths, shown.Libraries[0].Paths) {
		t.Errorf("a new library has\n%+v\nthe example\n%+v", made.Paths, shown.Libraries[0].Paths)
	}
}
