package inbox

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/services/change"
	"kontor/internal/testkit"
)

// An M4A that would lose a tag with its pictures leaves auto where it is: no
// import is tried, and the folder names file and tag (E-18).
func TestAutoLeavesUnfit(t *testing.T) {
	w, _ := newEars(t)
	must(t, (change.Libraries{model.MusicLibrary: w.changes}).Adopt(model.MusicLibrary))
	for i := 1; i <= 2; i++ {
		path := filepath.Join(w.folders[model.RootInbox], "prepare/Fer", fmt.Sprintf("%02d.m4a", i))
		tags := ferryTags("Night Ferry", "Test Duo")(i)
		tags["MOOD X"] = []string{fmt.Sprint(i)}
		testkit.Audio(t, path, tags)
		testkit.Pictures(t, path, 1)

		// Renamed once the picture is in: writing it would lose the tag too.
		data, err := os.ReadFile(path)
		must(t, err)
		copy(data[bytes.Index(data, []byte("MOOD X")):], "MOOD:2")
		must(t, os.WriteFile(path, data, 0o644))
	}
	now := time.Now().Add(time.Minute)
	w.pass(t, now)
	w.tidy = true
	w.deafen()
	must(t, w.takeAsked(context.Background(), ask{kind: askMove, folder: "prepare/Fer", wish: wish{Lane: autoLane}}))
	w.pass(t, now.Add(time.Hour))

	row := w.row(t, "auto/Fer")
	if !strings.HasSuffix(row.Problem, "01.m4a/MOOD:2") || (Result{Found: row}).Attempted() {
		t.Errorf("problem %q", row.Problem)
	}
	if id, state, err := w.changes.Tried("auto/Fer"); err != nil || id != 0 {
		t.Errorf("change %d %s, %v", id, state, err)
	}
	if _, err := os.Stat(filepath.Join(w.folders[model.RootInbox], "auto/Fer/01.m4a")); err != nil {
		t.Error(err)
	}
}
