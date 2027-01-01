package settings

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
