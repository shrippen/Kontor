package scan

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"kontor/internal/files"
	"kontor/internal/model"
)

// A link counts as the file behind it only if that lies in the library, seen
// without going there; in any doubt it counts as itself.
func TestStatLink(t *testing.T) {
	top := t.TempDir()
	library, out := filepath.Join(top, "library"), filepath.Join(top, "out")
	const sound = "more bytes than any of the links here has in its target"
	if err := errors.Join(
		os.MkdirAll(filepath.Join(library, "A"), 0o755),
		os.Mkdir(filepath.Join(library, "B"), 0o755),
		os.Mkdir(out, 0o755),
		os.WriteFile(filepath.Join(library, "A/1.flac"), []byte(sound), 0o644),
		os.WriteFile(filepath.Join(out, "1.flac"), []byte(sound), 0o644),
		os.Symlink(out, filepath.Join(library, "A/away")),
		os.Symlink(filepath.Join(out, "1.flac"), filepath.Join(library, "A/out.flac")),
		os.Symlink(".", filepath.Join(library, "A/same")),
	); err != nil {
		t.Fatal(err)
	}
	folders := files.Folders{model.RootLibrary: library}

	for name, c := range map[string]struct {
		target   string
		followed bool
	}{
		"beside":          {"../A/1.flac", true},
		"absolute":        {filepath.Join(library, "A/1.flac"), true},
		"out":             {filepath.Join(out, "1.flac"), false},
		"out, relative":   {"../../out/1.flac", false},
		"out and back":    {"../../library/A/1.flac", false},
		"chain":           {"../A/out.flac", false},
		"folder link":     {"../A/away/1.flac", false},
		"folder link, in": {"../A/same/1.flac", false},
		"not clean":       {"../A/away/../A/1.flac", false},
		"to a folder":     {"../A", false},
		"nowhere":         {"../A/2.flac", false},
	} {
		link := filepath.Join(library, "B", name+".flac")
		if err := os.Symlink(c.target, link); err != nil {
			t.Fatal(err)
		}
		got, err := Stat(folders, model.Place{Root: model.RootLibrary, Rel: "B/" + name + ".flac"})
		// Stat refuses a link out of the library itself.
		if errors.Is(err, files.ErrOutside) {
			got = listed(t, folders, name+".flac")
		} else if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		want := int64(len(c.target))
		if c.followed {
			want = int64(len(sound))
		}
		if got.Size != want {
			t.Errorf("%s: size %d, want %d", name, got.Size, want)
		}
	}
}

// listed is a file of B as a scan lists it.
func listed(t *testing.T, folders files.Folders, name string) model.File {
	t.Helper()
	_, list, _, err := Level(folders, model.Place{Root: model.RootLibrary, Rel: "B"})
	if err != nil {
		t.Fatal(err)
	}
	albums, bare, err := List(t.Context(), folders, model.RootLibrary)
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range append(append(list, albums["B"]...), bare["B"]...) {
		if file.Name == name {
			return file
		}
	}
	t.Fatalf("%s is not listed", name)
	return model.File{}
}
