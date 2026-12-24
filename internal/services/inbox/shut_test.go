package inbox

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/testkit"
)

// told are the folders with their problems.
func (w mixWorld) told(t *testing.T) map[string]string {
	t.Helper()
	found, err := w.Results()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, r := range found {
		out[r.Folder] = r.Problem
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
				if got[folder] != shutProblem+shut {
					t.Errorf("%s: %q", folder, got[folder])
				}
			}
			if other, there := got["preview/Other"]; !there || strings.HasPrefix(other, shutProblem) {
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
			if strings.HasPrefix(problem, shutProblem) {
				t.Errorf("still %s: %s", folder, problem)
			}
		}

		// A lane is no album: as the inbox itself.
		testkit.Close(t, dir("preview"))
		if err := w.Pass(context.Background(), time.Now(), OnlySearch); err == nil || len(w.told(t)) < 4 {
			t.Errorf("%v, %v", err, w.told(t))
		}
	})
}
