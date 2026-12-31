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

// A picture file far too large is none, and not read.
func TestCoverHugeFile(t *testing.T) {
	const huge, most = 200 << 20, 1 << 20
	folders := testkit.Folders(t)
	path := filepath.Join(folders[model.RootInbox], "cover.jpg")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, huge); err != nil {
		t.Fatal(err)
	}

	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	cover, err := scan.Cover(folders, model.Place{Root: model.RootInbox, Rel: "cover.jpg"})
	runtime.ReadMemStats(&after)
	if err != nil || len(cover.Thumb) > 0 {
		t.Errorf("cover of %d bytes, %v", len(cover.Thumb), err)
	}
	if took := after.TotalAlloc - before.TotalAlloc; took > most {
		t.Errorf("took %d MB", took>>20)
	}
}
