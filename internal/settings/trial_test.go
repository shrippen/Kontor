package settings

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// What is taken back stays beside kontor.yaml: it may hold lines nobody has
// elsewhere.
func TestTakeBackKeeps(t *testing.T) {
	dir := config(t, "new # by hand\n")
	before := filepath.Join(dir, "before")
	if err := os.WriteFile(before, []byte("old\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := TryOut(dir, before); err != nil {
		t.Fatal(err)
	}
	if err := TakeBack(dir, errors.New("no")); err != nil {
		t.Fatal(err)
	}
	if got := content(t, filepath.Join(dir, FileName)); got != "old\n" {
		t.Errorf("holds %q", got)
	}
	found, err := filepath.Glob(filepath.Join(dir, FileName+".*"))
	if err != nil || len(found) != 1 || content(t, found[0]) != "new # by hand\n" {
		t.Errorf("kept %q %v", found, err)
	}
}

// Settings put right by hand after a start that failed are tried, not taken
// back.
func TestTrialByHand(t *testing.T) {
	dir := config(t, "new\n")
	path, before := filepath.Join(dir, FileName), filepath.Join(dir, "before")
	if err := os.WriteFile(before, []byte("old\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := TryOut(dir, before); err != nil {
		t.Fatal(err)
	}
	starting := func(want bool) {
		t.Helper()
		if on, err := Starting(dir); err != nil || on != want {
			t.Fatalf("on trial: %v %v, want %v", on, err, want)
		}
	}
	starting(true)
	if err := os.WriteFile(path, []byte("by hand\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	starting(true)
	if got := content(t, path); got != "by hand\n" {
		t.Errorf("holds %q", got)
	}
	starting(false) // the same once more
	if got := content(t, path); got != "old\n" {
		t.Errorf("holds %q", got)
	}
}

// Until the restart Kontor answers where it did.
func TestListenOfTrial(t *testing.T) {
	const rest = "inbox: /m/in\nlibrary: /m/lib\ntrash: /m/trash\n"
	dir := config(t, rest+"listen: :2\n")
	before := filepath.Join(dir, "before")
	if err := os.WriteFile(before, []byte(rest+"listen: :1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := TryOut(dir, before); err != nil {
		t.Fatal(err)
	}
	if got, err := ListenOf(dir); err != nil || got != ":1" {
		t.Errorf("before the restart: %q %v", got, err)
	}
	if _, err := Starting(dir); err != nil {
		t.Fatal(err)
	}
	if got, err := ListenOf(dir); err != nil || got != ":2" {
		t.Errorf("after it: %q %v", got, err)
	}
}

// The comments of the entries of a list go with them.
func TestPatchListComments(t *testing.T) {
	const list = "lyrics_sources:\n  - lrclib # best one\n  # second choice\n  - genius\n"
	got := patch(t, "sure: 90\n"+list, fieldAt(t, "lyrics_sources"), "genius, lrclib")
	for _, want := range []string{"lrclib # best one", "# second choice\n  - genius"} {
		if !strings.Contains(got, want) {
			t.Errorf("lacks %q:\n%s", want, got)
		}
	}
}

// A list may stand below its key without being moved in.
func TestPatchFlushList(t *testing.T) {
	const text = "search_again:\n- 24h\n# the limit\nsure: 90\n"
	if got, want := patch(t, text, fieldAt(t, "search_again"), "12h"), "search_again:\n  - 12h\n# the limit\nsure: 90\n"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
}

// A list of choices always shows what holds: a browser sends the first one if
// none is marked.
func TestChoiceShown(t *testing.T) {
	set := defaults()
	set.Libraries = []Library{{Name: "x"}}
	for _, field := range append(Fields(), BookFields(0)...) {
		if got := set.Value(field.Path); field.Kind == KindChoice && !slices.Contains(field.Choices, got) {
			t.Errorf("%s shows %q of %q", field.Path, got, field.Choices)
		}
	}
}

// Brackets and dashes may stand at the start of their lines.
func TestPatchListForms(t *testing.T) {
	for _, list := range []string{"search_again: [\n  24h,\n]\n", "search_again:\n-\n  24h\n"} {
		got := patch(t, list+"# the limit\nsure: 90\n", fieldAt(t, "search_again"), "12h")
		set, err := decodedFrom(strings.NewReader("inbox: /i\nlibrary: /l\ntrash: /t\n" + got))
		if err != nil || set.Value("search_again") != "12h" || !strings.Contains(got, "# the limit\nsure: 90\n") {
			t.Errorf("%q: %q %v", list, got, err)
		}
	}
}

// So may those of the rules; the sections around stay.
func TestSaveFoldedFlow(t *testing.T) {
	dir := config(t, head+"paths: {\n  max_name: 100\n}\n"+tail)
	section, err := readOf(dir, PathsKey)
	if err != nil {
		t.Fatal(err)
	}
	const good = "paths:\n  max_name: 90\n"
	if err := saveOf(dir, PathsKey, good, section.Stamp, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := content(t, filepath.Join(dir, FileName)); got != head+good+tail {
		t.Errorf("holds %q", got)
	}
}
