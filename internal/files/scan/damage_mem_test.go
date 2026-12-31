package scan_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/testkit"
)

// The check of a large file takes no more memory than that of a small one.
func TestCheckMemory(t *testing.T) {
	const large, most = 100 << 20, 8 << 20
	folders := testkit.Folders(t)
	for _, name := range []string{"x.mp3", "x.flac", "x.ogg"} {
		path := filepath.Join(folders[model.RootInbox], name)
		testkit.Audio(t, path, nil)
		if err := os.Truncate(path, large); err != nil {
			t.Fatal(err)
		}

		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		if _, _, err := scan.Check(folders, model.Place{Root: model.RootInbox, Rel: name}); err != nil {
			t.Fatal(err)
		}
		runtime.ReadMemStats(&after)
		if took := after.TotalAlloc - before.TotalAlloc; took > most {
			t.Errorf("%s: took %d MB", name, took>>20)
		}
	}
}
