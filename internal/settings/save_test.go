package settings

import (
	"errors"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"
)

const (
	head = "# mine\ninbox: /a/in\nlibrary: /a/lib # here\n\n# rules\n"
	tail = "\n# about tags\ntags:\n  keep: [GENRE]\n"
	old  = "paths:\n  # by artist\n  rules:\n    - path: $a/$b\n\n  max_name: 100\n"
)

// readOf and saveOf do with a file what services/setup does with the draft.
func readOf(dir, key string) (Section, error) {
	data, err := os.ReadFile(filepath.Join(dir, FileName))
	if err != nil {
		return Section{}, err
	}
	return SectionOf(data, key)
}

func saveOf(dir, key, text, stamp string, now time.Time) error {
	old, err := os.ReadFile(filepath.Join(dir, FileName))
	if err != nil {
		return err
	}
	have, err := SectionOf(old, key)
	if err != nil {
		return err
	}
	if have.Stamp != stamp {
		return ErrOutdated
	}
	fresh, err := Patch(old, Parts{key: text})
	if err != nil {
		return err
	}
	if _, err := SectionOf(fresh, key); err != nil {
		return err
	}
	return Replace(dir, old, fresh, now)
}

// config writes a settings file into a folder of its own.
func config(t *testing.T, text string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(text), 0o640); err != nil {
		t.Fatal(err)
	}
	return dir
}

func content(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// Only the rules change, wherever they stand and with their line or without;
// the version before stays, with its rights.
func TestSaveSection(t *testing.T) {
	now := time.Date(2026, 12, 23, 10, 15, 30, 0, time.UTC)
	const text = "paths:\r\n  # new\r\n  rules:\r\n    - path: $x/$y\r\n"
	const saved = "paths:\n  # new\n  rules:\n    - path: $x/$y\n"
	for name, c := range map[string]struct{ file, text, want string }{
		"middle":       {head + old + tail, text, head + saved + tail},
		"without line": {head + old + tail, "rules:\n  - path: $x/$y\n", head + "paths:\n  rules:\n    - path: $x/$y\n" + tail},
		"last":         {head + old, text, head + saved},
		"no newline":   {head + strings.TrimSuffix(old, "\n"), text, head + saved},
		"first":        {old + tail, text, saved + tail},
		"on one line":  {head + "paths: {max_name: 100}\n" + tail, text, head + saved + tail},
		"none yet":     {head, text, head + saved},
	} {
		dir := config(t, c.file)
		section, err := readOf(dir, PathsKey)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if err := saveOf(dir, PathsKey, c.text, section.Stamp, now); err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		path := filepath.Join(dir, FileName)
		if got := content(t, path); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
		if got := content(t, path+".2026-12-23T10-15-30"); got != c.file {
			t.Errorf("%s: the version before: %q", name, got)
		}
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o640 {
			t.Errorf("%s: %v %v", name, info.Mode(), err)
		}
	}
}

// What would touch another setting, or was started from other rules, leaves
// the file and its folder alone.
func TestSaveSectionRefused(t *testing.T) {
	const good = "paths:\n  max_name: 90\n"
	for name, c := range map[string]struct {
		file, text string
		want       error
	}{
		"another setting":   {head + old + tail, good + "lyrics: false\n", ErrSection},
		"a document ends":   {head + old + tail, good + "---\ninbox: /b\n", ErrSection},
		"brace at the edge": {head + old + tail, "paths: {\nmax_name: 90\n}\n", ErrSection},
		"key in quotes":     {head + old + tail, "\"paths\":\n  max_name: 90\n", ErrSection},
		"key and a space":   {head + old + tail, "paths :\n  max_name: 90\n", ErrSection},
		"text at the edge":  {head + old + tail, "paths:\n  rules:\n    - path: \"$a/\n$b\"\n", ErrSection},
		"rules changed":     {head + old + tail, good, ErrOutdated},
		"not yaml":          {head + old + tail, "paths: [", ErrSection},
		"unknown to rules":  {head + old + tail, "paths:\n  pfad: x\n", ErrSection},
	} {
		dir := config(t, c.file)
		section, _ := readOf(dir, PathsKey)
		if name == "rules changed" {
			section.Stamp = "other"
		}
		if err := saveOf(dir, PathsKey, c.text, section.Stamp, time.Now()); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
		if got := content(t, filepath.Join(dir, FileName)); got != c.file {
			t.Errorf("%s: the file is now %q", name, got)
		}
		if all, err := os.ReadDir(dir); err != nil || len(all) != 1 {
			t.Errorf("%s: %d files %v", name, len(all), err)
		}
	}
}

// Rules written in a way the page cannot find again are no part of their own.
func TestReadSectionUnread(t *testing.T) {
	for _, text := range []string{"\"paths\":\n  max_name: 90\n", "paths :\n  max_name: 90\n", "paths: {\nmax_name: 90\n}\n"} {
		if got, err := readOf(config(t, head+text), PathsKey); !errors.Is(err, ErrSection) {
			t.Errorf("%q: %+v %v", text, got, err)
		}
	}
}

func noted(string) error { return nil }

// Rights the umask would take stay, and a change made at the last moment is
// not written over.
func TestReplace(t *testing.T) {
	dir := config(t, old)
	path := filepath.Join(dir, FileName)
	if err := os.Chmod(path, 0o664); err != nil {
		t.Fatal(err)
	}
	if err := replace(path, []byte(old), []byte("new\n"), time.Now(), noted); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o664 {
		t.Errorf("%v %v", info.Mode(), err)
	}

	later := time.Now().Add(time.Minute)
	if err := replace(path, []byte("what was read\n"), []byte("newer\n"), later, noted); !errors.Is(err, ErrOutdated) {
		t.Error(err)
	}
	if got := content(t, path); got != "new\n" {
		t.Errorf("%q", got)
	}
	if _, err := os.Stat(path + partExt); !errors.Is(err, os.ErrNotExist) {
		t.Error("the part stays:", err)
	}
}

// A link to the file stays one.
func TestSaveSectionLink(t *testing.T) {
	real, dir := config(t, head+old), t.TempDir()
	if err := os.Symlink(filepath.Join(real, FileName), filepath.Join(dir, FileName)); err != nil {
		t.Fatal(err)
	}
	section, err := readOf(dir, PathsKey)
	if err != nil {
		t.Fatal(err)
	}
	if err := saveOf(dir, PathsKey, "paths:\n  max_name: 90\n", section.Stamp, time.Now()); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(filepath.Join(dir, FileName)); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("%v %v", info, err)
	}
	if got := content(t, filepath.Join(real, FileName)); !strings.HasSuffix(got, "max_name: 90\n") {
		t.Errorf("%q", got)
	}
}

// "tags:" is written like "paths:", also into a file without it (S-05).
func TestSaveTagSection(t *testing.T) {
	for name, file := range map[string]string{"with": "inbox: /in\ntags:\n  keep: [A]\n# c\nlyrics: true\n", "without": "inbox: /in\n"} {
		dir := t.TempDir()
		path := filepath.Join(dir, FileName)
		if err := os.WriteFile(path, []byte(file), 0o600); err != nil {
			t.Fatal(err)
		}
		section, err := readOf(dir, TagsKey)
		if err != nil {
			t.Fatal(name, err)
		}
		if err := saveOf(dir, TagsKey, "remove: [B]", section.Stamp, time.Now()); err != nil {
			t.Fatal(name, err)
		}
		got, err := readOf(dir, TagsKey)
		if data, _ := os.ReadFile(path); err != nil || got.Text != "tags:\n  remove: [B]\n" || !strings.HasPrefix(string(data), "inbox: /in\n") ||
			name == "with" && !strings.HasSuffix(string(data), "# c\nlyrics: true\n") {
			t.Errorf("%s: %q, %v", name, data, err)
		}
		if err := saveOf(dir, TagsKey, "remove: [C]", section.Stamp, time.Now().Add(time.Second)); !errors.Is(err, ErrOutdated) {
			t.Errorf("%s: outdated: %v", name, err)
		}
		if err := saveOf(dir, TagsKey, "paths: {}", got.Stamp, time.Now().Add(time.Second)); err == nil {
			t.Errorf("%s: saved another section", name)
		}
	}
}

// A genre becomes one name or a list; the rules are written back as read.
func TestReadGenreRules(t *testing.T) {
	set, err := ReadTags("genres:\n  map:\n    Pop Rock: Rock\n    Synthpop: [Pop, Electronic]\n  drop: [live]\n")
	if err != nil {
		t.Fatal(err)
	}
	want := Genres{Map: map[string]GenreList{"Pop Rock": {"Rock"}, "Synthpop": {"Pop", "Electronic"}}, Drop: []string{"live"}}
	if !reflect.DeepEqual(set.Genres, want) {
		t.Errorf("got %v", set.Genres)
	}
	text, err := set.Text()
	if err != nil {
		t.Fatal(err)
	}
	if again, err := ReadTags(text); err != nil || !reflect.DeepEqual(again.Genres, want) {
		t.Errorf("again %v: %v\n%s", again, err, text)
	}
	if _, err := ReadTags("genres: {mpa: {}}"); err == nil {
		t.Error("an unknown key")
	}
}

// fullDiskEnv is set in the process whose files must stay small.
const fullDiskEnv = "KONTOR_TEST_FULL_DISK"

// A new file the disk did not take whole never gets the place of the old one:
// the way back of settings that keep Kontor from starting (trial.go). The limit
// counts for the whole process, also for the log "go test" writes meanwhile, so
// the test calls itself.
func TestSwapInFullDisk(t *testing.T) {
	if os.Getenv(fullDiskEnv) != "" {
		swapInFullDisk(t)
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestSwapInFullDisk$")
	cmd.Env = append(os.Environ(), fullDiskEnv+"=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
}

func swapInFullDisk(t *testing.T) {
	path := filepath.Join(config(t, old), FileName)
	var was syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &was); err != nil {
		t.Fatal(err)
	}
	signal.Ignore(syscall.SIGXFSZ)
	if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &syscall.Rlimit{Cur: 8, Max: was.Max}); err != nil {
		t.Fatal(err)
	}

	err := swapIn(path, []byte("longer than eight bytes\n"), 0o600, nil)
	// With -cover the process still writes what it covered.
	if back := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &was); back != nil {
		t.Fatal(back)
	}
	if err == nil {
		t.Error("a file cut short was taken")
	}
	if got := content(t, path); got != old {
		t.Errorf("holds %q", got)
	}
	if _, err := os.Stat(path + partExt); !errors.Is(err, os.ErrNotExist) {
		t.Error("the part stays:", err)
	}
}
