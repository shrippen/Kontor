package inbox

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"kontor/internal/model"
)

// The note that a kept ask was not done goes with its folder: another album
// laid under the name later is not told of it.
func TestDroppedGoesWithFolder(t *testing.T) {
	w := fogWorld(t, "preview/Fog", true)
	s := w.rewired()
	served(t, s)
	askedPreview(t, s)
	w.replaced(t, "preview/Fog")
	s = w.restarted(t)
	after := &waitWorld{Service: s}
	if row, _ := after.shown(t, "preview/Fog"); !row.Dropped {
		t.Fatal("no reason shown")
	}

	must(t, os.RemoveAll(filepath.Join(w.folders[model.RootInbox], "preview/Fog")))
	must(t, s.Pass(context.Background(), quietNow(), OnlySearch))
	w.replaced(t, "preview/Fog")
	must(t, s.Pass(context.Background(), quietNow(), OnlySearch))
	if row, _ := after.shown(t, "preview/Fog"); row.Folder == "" || row.Dropped {
		t.Errorf("row %+v", row)
	}
}
