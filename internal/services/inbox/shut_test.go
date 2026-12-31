package inbox

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/testkit"
)

// shutWords begin the problem of a folder nobody may look into.
const shutWords = "no right to look into "

// told are the folders with their problems.
func (w mixWorld) told(t *testing.T) map[string]string {
	t.Helper()
	found, err := w.Results()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, r := range found {
		out[r.Folder] = r.Problem.String()
	}
	return out
}

// An inbox folder nobody may look into is told and waits; the others go on, and once
// it can be read it is searched. One searched before is not forgotten.
func TestPassShut(t *testing.T) {
	testkit.AsUser(t, func(t *testing.T) {
		w := newMix(t)
		w.write(t, "preview/New/CD1/1.flac")
		w.write(t, "preview/Other/1.flac")
		w.write(t, "bootleg/Live/1.flac")
		pass := func() map[string]string {
			t.Helper()
			if err := w.Pass(context.Background(), time.Now().Add(time.Hour), OnlySearch); err != nil {
				t.Fatal(err)
			}
			return w.told(t)
		}
		dir := func(rel string) string { return filepath.Join(w.folders[model.RootInbox], rel) }

		testkit.Close(t, dir(mix+"/CD2"))
		testkit.Close(t, dir("preview/New"))
		testkit.Close(t, dir("bootleg/Live"))
		for range 2 {
			got := pass()
			for folder, shut := range map[string]string{mix: mix + "/CD2", "preview/New": "preview/New", "bootleg/Live": "bootleg/Live"} {
				if got[folder] != shutWords+shut {
					t.Errorf("%s: %q", folder, got[folder])
				}
			}
			if other, there := got["preview/Other"]; !there || strings.HasPrefix(other, shutWords) {
				t.Errorf("the other: %v", got)
			}
		}
		if current, err := w.holding(t.Context()); err != nil || len(current) != 1 {
			t.Errorf("may be moved or imported: %v %v", current, err)
		}

		for _, folder := range []string{mix + "/CD2", "preview/New", "bootleg/Live"} {
			if err := os.Chmod(dir(folder), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		for folder, problem := range pass() {
			if strings.HasPrefix(problem, shutWords) {
				t.Errorf("still %s: %s", folder, problem)
			}
		}

		// The album itself instead of what lies in it: the folder to unlock is told.
		testkit.Close(t, dir(mix+"/CD2"))
		pass()
		testkit.Close(t, dir(mix))
		if got := pass()[mix]; got != shutWords+mix {
			t.Errorf("told: %q", got)
		}
	})
}

// A lane nobody may look into holds up none of the others: it is told, and what was
// known in it stays.
func TestPassShutLane(t *testing.T) {
	testkit.AsUser(t, func(t *testing.T) {
		w := newMix(t)
		w.write(t, "bootleg/Live/1.flac")
		pass := func() map[string]string {
			t.Helper()
			if err := w.Pass(context.Background(), time.Now().Add(time.Hour), OnlySearch); err != nil {
				t.Fatal(err)
			}
			return w.told(t)
		}
		pass()
		lane := filepath.Join(w.folders[model.RootInbox], "bootleg")
		testkit.Close(t, lane)
		w.write(t, "auto/New/1.flac")
		got := pass()
		if _, there := got["bootleg/Live"]; len(got) != 3 || !there || !slices.Equal(w.Shut(), model.Shut{"bootleg"}) {
			t.Errorf("%v, shut %q", got, w.Shut())
		}
		// Nothing can be done with what was known in it.
		found, err := w.Results()
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range found {
			if in := r.Folder == "bootleg/Live"; r.Askable == in {
				t.Errorf("%s: may be asked for: %v", r.Folder, r.Askable)
			}
		}

		// With the right to list it alone, it is not the album in it that is shut.
		if err := os.Chmod(lane, 0o444); err != nil {
			t.Fatal(err)
		}
		if got := pass()["bootleg/Live"]; got != "" || !slices.Equal(w.Shut(), model.Shut{"bootleg"}) {
			t.Errorf("listed: %q, shut %q", got, w.Shut())
		}
		if err := os.Chmod(lane, 0o755); err != nil {
			t.Fatal(err)
		}
		if pass(); w.Shut() != nil {
			t.Errorf("still shut: %q", w.Shut())
		}

		testkit.Close(t, w.folders[model.RootInbox])
		if err := w.Pass(context.Background(), time.Now(), OnlySearch); err == nil || len(w.told(t)) != 3 {
			t.Errorf("the inbox itself: %v, %v", err, w.told(t))
		}
	})
}
