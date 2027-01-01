package plugin

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// packed makes a package; a header without a type is a file with the content.
func packed(t *testing.T, heads ...tar.Header) *bytes.Buffer {
	t.Helper()
	out := &bytes.Buffer{}
	zipped := gzip.NewWriter(out)
	archive := tar.NewWriter(zipped)
	for _, head := range heads {
		content := ""
		if head.Typeflag == 0 {
			head.Typeflag, content, head.Linkname = tar.TypeReg, head.Linkname, ""
			head.Size = int64(len(content))
		}
		if err := archive.WriteHeader(&head); err != nil {
			t.Fatal(err)
		}
		if _, err := archive.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(archive.Close(), zipped.Close()); err != nil {
		t.Fatal(err)
	}
	return out
}

func file(name, content string) tar.Header { return tar.Header{Name: name, Linkname: content} }

func version1(text string) []tar.Header {
	return []tar.Header{file("plugin.yaml", "command: [./run]\n"), {Name: "run", Linkname: text, Mode: 0o755}}
}

func textOf(t *testing.T, path string) string {
	t.Helper()
	text, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

func newTestShelf(t *testing.T) (Shelf, string) {
	t.Helper()
	dir := t.TempDir()
	shelf, err := NewShelf(dir)
	if err != nil {
		t.Fatal(err)
	}
	return shelf, dir
}

// install unpacks a version and puts it in place.
func install(t *testing.T, shelf Shelf, text string) {
	t.Helper()
	if _, err := shelf.Unpack("one", packed(t, version1(text)...)); err != nil {
		t.Fatal(err)
	}
	if err := shelf.Put("one"); err != nil {
		t.Fatal(err)
	}
}

func TestShelfPutAndBack(t *testing.T) {
	shelf, dir := newTestShelf(t)
	install(t, shelf, "1")
	if shelf.HasBefore("one") {
		t.Error("a first version has one before it")
	}
	if err := shelf.Back("one"); !errors.Is(err, ErrNoneBefore) {
		t.Errorf("back from the first: %v", err)
	}
	kept := filepath.Join(dir, "one", dataFolder, "session")
	if err := os.MkdirAll(filepath.Dir(kept), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(kept, []byte("s"), 0o600); err != nil {
		t.Fatal(err)
	}

	run := filepath.Join(dir, "one", "run")
	install(t, shelf, "2")
	if got := textOf(t, run) + textOf(t, kept); got != "2s" {
		t.Errorf("after an update: %q", got)
	}
	for _, want := range []string{"1s", "2s", "1s"} {
		if err := shelf.Back("one"); err != nil {
			t.Fatal(err)
		}
		if got := textOf(t, run) + textOf(t, kept); got != want {
			t.Errorf("after going back: %q, want %q", got, want)
		}
	}

	found, err := Find(dir)
	if err != nil || len(found) != 1 || found[0].Name != "one" {
		t.Errorf("the work folders count as plugins: %v %v", found, err)
	}
}

// A program that is killed at any point of a swap leaves one whole version
// with its data after the next start.
func TestShelfRepair(t *testing.T) {
	type folders map[string]string // path: content
	both := folders{".old/one/plugin.yaml": "p", ".old/one/run": "old", ".new/one/plugin.yaml": "p", ".new/one/run": "new"}
	with := func(extra ...string) folders {
		out := folders{}
		for path, text := range both {
			out[path] = text
		}
		for _, path := range extra {
			out[path] = "s"
		}
		return out
	}
	for name, tree := range map[string]folders{
		"old moved away":         with(".old/one/data/session", ".old/one.swap"),
		"data handed on":         with(".new/one/data/session", ".old/one.swap"),
		"only unpacked":          {"one/plugin.yaml": "p", "one/run": "old", "one/data/session": "s", ".new/one/half": "x"},
		"back, not yet put away": {"one/plugin.yaml": "p", "one/run": "old", "one/data/session": "s", ".new/one/run": "new"},
	} {
		t.Run(name, func(t *testing.T) {
			shelf, dir := newTestShelf(t)
			for path, text := range tree {
				full := filepath.Join(dir, path)
				if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if err := shelf.Repair(); err != nil {
				t.Fatal(err)
			}
			if got := textOf(t, filepath.Join(dir, "one/run")) + textOf(t, filepath.Join(dir, "one/data/session")); got != "olds" {
				t.Errorf("got %q", got)
			}
			if there(filepath.Join(dir, newFolder)) {
				t.Error("the work folder is left")
			}
		})
	}
}

// Kontor made an empty data/ where the plugin was.
func TestShelfRepairBesideKontor(t *testing.T) {
	shelf, dir := newTestShelf(t)
	install(t, shelf, "1")
	install(t, shelf, "2")
	if err := os.RemoveAll(shelf.place("one")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, oldFolder, "one.swap"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "one", dataFolder), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := shelf.Repair(); err != nil {
		t.Fatal(err)
	}
	if got := textOf(t, filepath.Join(dir, "one/run")); got != "1" {
		t.Errorf("got %q", got)
	}
}

func TestShelfRepairWithoutFolder(t *testing.T) {
	shelf, err := NewShelf(filepath.Join(t.TempDir(), "none"))
	if err != nil {
		t.Fatal(err)
	}
	if err := shelf.Repair(); err != nil {
		t.Error(err)
	}
}

func TestUnpack(t *testing.T) {
	shelf, _ := newTestShelf(t)
	whole := append(version1("1"), tar.Header{Name: "pax", Typeflag: tar.TypeXGlobalHeader, PAXRecords: map[string]string{"comment": "c"}},
		tar.Header{Name: "./", Typeflag: tar.TypeDir}, tar.Header{Name: "bin/", Typeflag: tar.TypeDir},
		tar.Header{Name: "bin/prog", Typeflag: tar.TypeSymlink, Linkname: "../lib/prog"}, file("lib/prog", "p"))
	plugin, err := shelf.Unpack("one", packed(t, whole...))
	if err != nil {
		t.Fatal(err)
	}
	for path, mode := range map[string]os.FileMode{"run": 0o100, "plugin.yaml": 0} {
		info, err := os.Stat(filepath.Join(plugin.dir, path))
		if err != nil || info.Mode()&0o100 != mode {
			t.Errorf("%s: %v %v", path, info.Mode(), err)
		}
	}
	if got := textOf(t, filepath.Join(plugin.dir, "bin/prog")); got != "p" {
		t.Errorf("the link leads to %q", got)
	}
}

func TestUnpackRefuses(t *testing.T) {
	link := func(name, to string) tar.Header {
		return tar.Header{Name: name, Typeflag: tar.TypeSymlink, Linkname: to}
	}
	for name, heads := range map[string][]tar.Header{
		"no manifest":       {file("run", "")},
		"path out":          {file("../evil", "x")},
		"absolute path":     {file("/evil", "x")},
		"path out deeper":   {file("a/../../evil", "x")},
		"data":              {file("data/session", "x")},
		"data in disguise":  {file("./data/session", "x")},
		"absolute link":     {link("a", "/etc/passwd")},
		"link out":          {link("a", "../../secret")},
		"link out by a dir": {link("a", ".."), link("b", "a/..")},
		"link to nothing":   {link("a", "gone")},
		"file by a link":    {link("a", ".."), file("a/evil", "x")},
		"twice":             {file("a", "x"), file("a", "y")},
		"over a link":       {file("b", "x"), link("a", "b"), file("a", "y")},
		"hard link":         {file("b", "x"), {Name: "a", Typeflag: tar.TypeLink, Linkname: "b"}},
		"device":            {{Name: "a", Typeflag: tar.TypeChar}},
		"pipe":              {{Name: "a", Typeflag: tar.TypeFifo}},
	} {
		t.Run(name, func(t *testing.T) {
			shelf, dir := newTestShelf(t)
			if err := os.WriteFile(filepath.Join(dir, "secret"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
			if name != "no manifest" {
				heads = append(version1("1"), heads...)
			}
			if _, err := shelf.Unpack("one", packed(t, heads...)); !errors.Is(err, ErrPackage) {
				t.Errorf("got %v", err)
			}
			for _, path := range []string{"evil", ".new/evil"} {
				if there(filepath.Join(dir, path)) {
					t.Errorf("%s was written", path)
				}
			}
		})
	}
}

func TestUnpackRefusesDamage(t *testing.T) {
	shelf, _ := newTestShelf(t)
	whole := packed(t, version1("some text of the program")...).Bytes()
	for name, data := range map[string][]byte{"no gzip": []byte("hello"), "cut": whole[:len(whole)-20]} {
		if _, err := shelf.Unpack("one", bytes.NewReader(data)); !errors.Is(err, ErrPackage) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, name := range []string{"", ".", "..", ".new", "a/b", "A", "-x"} {
		if _, err := shelf.Unpack(name, bytes.NewReader(whole)); !errors.Is(err, ErrPackage) {
			t.Errorf("the name %q: %v", name, err)
		}
	}
}

// A plugin whose folder the owner removed stays away: no swap took it.
func TestShelfRemovedByHand(t *testing.T) {
	shelf, _ := newTestShelf(t)
	install(t, shelf, "1")
	install(t, shelf, "2")
	if err := os.RemoveAll(shelf.place("one")); err != nil {
		t.Fatal(err)
	}
	if err := shelf.Repair(); err != nil {
		t.Fatal(err)
	}
	if there(shelf.place("one")) {
		t.Error("it is back")
	}
}

// The version before the last is put aside whole, and removed later.
func TestShelfSweep(t *testing.T) {
	shelf, dir := newTestShelf(t)
	for _, version := range []string{"1", "2", "3"} {
		install(t, shelf, version)
	}
	gone, err := filepath.Glob(filepath.Join(dir, ".gone", "*", "plugin", "run"))
	if err != nil || len(gone) != 1 || textOf(t, gone[0]) != "1" {
		t.Errorf("put aside: %q %v", gone, err)
	}
	if err := shelf.Sweep(); err != nil || there(filepath.Join(dir, ".gone")) {
		t.Error("it is left", err)
	}
}

// A swap that fails leaves all as it was: the version before too, and no mark
// by which Repair would bring back what the owner removes later.
func TestShelfFailedSwap(t *testing.T) {
	shelf, _ := newTestShelf(t)
	install(t, shelf, "1")
	install(t, shelf, "2")

	// Nothing was unpacked: the swap fails once the plugin was moved away.
	if err := shelf.Put("one"); err == nil {
		t.Fatal("put nothing in place")
	}
	if got := textOf(t, filepath.Join(shelf.place("one"), "run")); got != "2" {
		t.Errorf("in place: %q", got)
	}
	if !shelf.HasBefore("one") || there(shelf.mark("one")) {
		t.Error("the version before is gone, or the mark is left")
	}
}

// There is no way back for a plugin whose folder the owner removed.
func TestShelfBackRemoved(t *testing.T) {
	shelf, _ := newTestShelf(t)
	install(t, shelf, "1")
	install(t, shelf, "2")
	if err := os.RemoveAll(shelf.place("one")); err != nil {
		t.Fatal(err)
	}
	if err := shelf.Back("one"); !errors.Is(err, ErrNoneBefore) || there(shelf.place("one")) {
		t.Errorf("back: %v", err)
	}
}

// Killed or stuck at any point, a swap loses no data/: it ends up in place, or
// Repair leaves it where it is and says so.
func TestShelfRepairKeepsData(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"only data was there":             {".old/one/other": "x", ".new/one/plugin.yaml": "p", ".new/one/data/session": "s"},
		"put back by the owner":           {"one/plugin.yaml": "p", ".new/one/plugin.yaml": "p", ".new/one/data/session": "s"},
		"and kept in the old":             {"one/plugin.yaml": "p", ".old/one/plugin.yaml": "p", ".old/one/data/session": "s"},
		"Kontor made an empty one":        {"one/plugin.yaml": "p", "one/data/": "", ".new/one/data/session": "s"},
		"and the real one is in the old":  {"one/plugin.yaml": "p", "one/data/": "", ".old/one/plugin.yaml": "p", ".old/one/data/session": "s"},
		"another data is there, old kept": {"one/plugin.yaml": "p", "one/data/other": "o", ".old/one/data/session": "s"},
		"another data is there":           {"one/plugin.yaml": "p", "one/data/other": "o", ".new/one/data/session": "s"},
	} {
		t.Run(name, func(t *testing.T) {
			shelf, dir := newTestShelf(t)
			files[".old/one.swap"] = ""
			for path, text := range files {
				full := filepath.Join(dir, path)
				if strings.HasSuffix(path, "/") {
					if err := os.MkdirAll(full, 0o755); err != nil {
						t.Fatal(err)
					}
					continue
				}
				if err := errors.Join(os.MkdirAll(filepath.Dir(full), 0o755), os.WriteFile(full, []byte(text), 0o600)); err != nil {
					t.Fatal(err)
				}
			}
			err := shelf.Repair()
			if there(filepath.Join(dir, "one/data/session")) {
				if err != nil {
					t.Error(err)
				}
				return
			}
			kept := there(filepath.Join(dir, ".new/one/data/session")) || there(filepath.Join(dir, ".old/one/data/session"))
			if err == nil || !kept || !there(shelf.mark("one")) {
				t.Errorf("the session is gone: %v", err)
			}
		})
	}
}

// While a swap is stuck nothing else is done to the plugin.
func TestShelfStuck(t *testing.T) {
	shelf, _ := newTestShelf(t)
	install(t, shelf, "1")
	install(t, shelf, "2")
	if err := os.WriteFile(shelf.mark("one"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	_, unpacked := shelf.Unpack("one", packed(t, version1("3")...))
	for what, err := range map[string]error{"unpack": unpacked, "put": shelf.Put("one"), "back": shelf.Back("one"), "discard": shelf.Discard("one")} {
		if !errors.Is(err, ErrStuck) {
			t.Errorf("%s: %v", what, err)
		}
	}
}

// A package cannot fill the disk with folders, nor the memory with its
// plugin.yaml.
func TestShelfUnpackBounds(t *testing.T) {
	shelf, _ := newTestShelf(t)
	for name, files := range map[string][]tar.Header{
		"deep":     append(version1("1"), file(strings.Repeat("d/", 200)+"f", "")),
		"manifest": {file("plugin.yaml", "command: [./run]\n#"+strings.Repeat("x", 2<<20)), {Name: "run", Linkname: "1", Mode: 0o755}},
	} {
		if _, err := shelf.Unpack("one", packed(t, files...)); !errors.Is(err, ErrPackage) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
