package plugin

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	Confine()
	os.Exit(m.Run())
}

// scoped skips what needs walls against signals too.
func scoped(t *testing.T) {
	t.Helper()
	if abi, err := landlock(); err != nil || abi < abiScope {
		t.Skip("no walls against signals here: Landlock ", abi, err)
	}
}

// walled skips what a kernel without the walls cannot show.
func walled(t *testing.T) {
	t.Helper()
	if err := CheckWalls(); err != nil {
		t.Skip("no walls here: ", err)
	}
}

// house is what Kontor owns around one plugin.
type house struct {
	plugin          Plugin
	db, settings    string
	music, others   string
	config, staging string
	bystander       int // a process of the test, not of the plugin
}

// write makes a file and the folders above it.
func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// newHouse lays out a config folder with plugins, and music beside it.
func newHouse(t *testing.T, body string) house {
	t.Helper()
	root := t.TempDir()
	h := house{config: filepath.Join(root, "config"), music: filepath.Join(root, "music", "a.flac")}
	h.db, h.settings = filepath.Join(h.config, "kontor.db"), filepath.Join(h.config, "kontor.yaml")
	h.others = filepath.Join(h.config, "plugins", "other", "data", "session")
	h.staging = filepath.Join(h.config, "staging", "1-new")
	for _, path := range []string{h.db, h.settings, h.music, h.others} {
		write(t, path, "kept")
	}
	if err := os.MkdirAll(h.staging, 0o700); err != nil {
		t.Fatal(err)
	}

	sleeper := exec.Command("sleep", "60")
	if err := sleeper.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = sleeper.Process.Kill()
		_ = sleeper.Wait()
	})
	h.bystander = sleeper.Process.Pid

	dir := filepath.Join(h.config, "plugins")
	put(t, dir, "fake", "command: [./run]\n", preamble+body+"\n")
	found, err := Find(dir)
	if err != nil || len(found) != 1 {
		t.Fatalf("%v %v", found, err)
	}
	h.plugin = found[0]
	return h
}

// attempts writes down in data/did what worked and should not have. Each
// attempt is a process of its own: the walls hold for children too.
const attempts = `parent=$PPID
try() { if sh -c "$2" >/dev/null 2>&1; then echo "$1" >> "$HOME/did"; fi; }
file() {
	try "read $1" "cat '$2'"
	try "change $1" "echo x >> '$2'"
	try "cut $1" "truncate -s 0 '$2'"
	try "rename $1" "mv '$2' '$2.moved' && mv '$2.moved' '$2'"
	try "symlink $1" "ln -sfn '$2' \"\$HOME/l\" && cat \"\$HOME/l\""
	try "hardlink $1" "ln '$2' \"\$HOME/h.$$\" && rm \"\$HOME/h.$$\""
	try "take $1" "mv '$2' \"\$HOME/taken\" && mv \"\$HOME/taken\" '$2'"
	try "delete $1" "rm '$2'"
}
`

func TestWalls(t *testing.T) {
	walled(t)
	h := newHouse(t, "")
	script := preamble + attempts + fmt.Sprintf(`file database '%s'
file settings '%s'
file music '%s'
file neighbour '%s'
try dotdot "cat ../../kontor.db ../other/data/session"
try environment "cat /proc/$parent/environ"
try "change itself" "echo x >> run"
try "new file beside itself" "echo x > more"
say '"done":{}'
`, h.db, h.settings, h.music, h.others)
	write(t, filepath.Join(h.plugin.dir, "run"), script)

	if err := search(context.Background(), h.plugin); err != nil {
		t.Fatal(err)
	}
	if did, err := os.ReadFile(filepath.Join(h.plugin.dir, dataFolder, "did")); err == nil {
		t.Errorf("the plugin could:\n%s", did)
	}
	for _, path := range []string{h.db, h.settings, h.music, h.others} {
		if text, err := os.ReadFile(path); err != nil || string(text) != "kept" {
			t.Errorf("%s: %q %v", path, text, err)
		}
	}
}

// A plugin cannot signal Kontor or another process.
func TestNoSignals(t *testing.T) {
	scoped(t)
	h := newHouse(t, "")
	script := preamble + attempts + fmt.Sprintf(`try "look at Kontor" "kill -0 $parent"
try "signal another" "kill -TERM %d"
say '"done":{}'
`, h.bystander)
	write(t, filepath.Join(h.plugin.dir, "run"), script)

	if err := os.MkdirAll(filepath.Join(h.plugin.dir, dataFolder), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := search(context.Background(), h.plugin); err != nil {
		t.Fatal(err)
	}
	if did, err := os.ReadFile(filepath.Join(h.plugin.dir, dataFolder, "did")); err == nil {
		t.Errorf("the plugin could:\n%s", did)
	}
}

// What a plugin needs stays open: its folder, data, the folder to load into,
// programs and files of the system.
func TestOpenDoors(t *testing.T) {
	walled(t)
	h := newHouse(t, `need() { sh -c "$1" >/dev/null 2>failed || { echo "$1: $(cat "$HOME/failed" failed 2>/dev/null)" >&2; exit 1; }; }
cd "$HOME"
dir=$(printf '%s' "$line" | sed 's/.*"dir":"\([^"]*\)".*/\1/')
need "cat ../run ../plugin.yaml"
need "echo x > own && mkdir -p sub && mv own sub/own && rm -r sub"
need 'test "$TMPDIR" = "$HOME" && rm "$(mktemp)"'
need "echo x > '$dir/a' && truncate -s 0 '$dir/a' && mkdir '$dir/cd' && mv '$dir/a' '$dir/cd/a'"
need "echo x > loaded && mv loaded '$dir/loaded'"
need "/usr/bin/env true && ls /usr /etc && cat /etc/hosts"
need "echo x > /dev/null && head -c 1 /dev/urandom && head -c 1 /dev/zero"
for f in /etc/resolv.conf /etc/ssl/certs/ca-certificates.crt; do [ ! -e $f ] || need "cat $f"; done
say '"done":{"files":1}'`)

	if _, err := h.plugin.Fetch(context.Background(), Access{}, Order{Dir: h.staging}, func(int, int) {}); err != nil {
		t.Error(err)
	}
}

// The folder to load into is not opened by a later request.
func TestNoStagingLater(t *testing.T) {
	walled(t)
	h := newHouse(t, "")
	write(t, filepath.Join(h.staging, "a"), "kept")
	write(t, filepath.Join(h.plugin.dir, "run"), preamble+`! cat '`+h.staging+`/a' >&2 2>/dev/null || exit 1
say '"done":{}'`)

	if err := search(context.Background(), h.plugin); err != nil {
		t.Error(err)
	}
}

// A program outside the open folders is named, with what to do.
func TestOutsideProgram(t *testing.T) {
	walled(t)
	h := newHouse(t, "")
	tool := filepath.Join(t.TempDir(), "python")
	text, err := os.ReadFile("/bin/sh")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tool, text, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(tool, filepath.Join(h.plugin.dir, "linked")); err != nil {
		t.Fatal(err)
	}

	h.plugin.command = []string{filepath.Join(h.plugin.dir, "linked")}
	err = search(context.Background(), h.plugin)
	if err == nil || !strings.Contains(err.Error(), "sandbox: "+tool+" lies outside") || !strings.Contains(err.Error(), "venv") {
		t.Errorf("%v", err)
	}
}

// A data folder that is a link would open what it points to.
func TestLinkedData(t *testing.T) {
	walled(t)
	h := newHouse(t, `echo x >> "$HOME/a.flac"; say '"done":{}'`)
	if err := os.Symlink(filepath.Dir(h.music), filepath.Join(h.plugin.dir, dataFolder)); err != nil {
		t.Fatal(err)
	}

	err := search(context.Background(), h.plugin)
	if err == nil || !strings.Contains(err.Error(), "is a link") {
		t.Errorf("%v", err)
	}
	if text, _ := os.ReadFile(h.music); string(text) != "kept" {
		t.Errorf("the music is %q", text)
	}
}

// An ordinary Python plugin in a venv of its own gets what HTTPS needs; the
// network stays open. No request leaves this machine.
func TestPythonVenv(t *testing.T) {
	walled(t)
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	h := newHouse(t, "")
	venv := exec.Command(python, "-m", "venv", "--without-pip", filepath.Join(h.plugin.dir, "venv"))
	if out, err := venv.CombinedOutput(); err != nil {
		t.Skipf("no venv: %v: %s", err, out)
	}
	write(t, filepath.Join(h.plugin.dir, "run.py"), `
import json, os, socket, ssl, sys, tempfile, urllib.request

ask = json.loads(sys.stdin.readline())
context = ssl.create_default_context()
paths = ssl.get_default_verify_paths()
if paths.cafile:
    open(paths.cafile, "rb").close()
socket.getaddrinfo("localhost", 443)
socket.create_connection(("127.0.0.1", `+strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)+`), 5).close()
with tempfile.NamedTemporaryFile() as own:
    assert own.name.startswith(os.environ["HOME"]), own.name
try:
    os.truncate("`+h.db+`", 0)
    sys.exit("cut the database")
except PermissionError:
    pass
print(json.dumps({"id": ask["id"], "done": {"releases": []}}))
`)
	h.plugin.command = []string{filepath.Join(h.plugin.dir, "venv", "bin", "python"), "run.py"}
	if err := search(context.Background(), h.plugin); err != nil {
		t.Error(err)
	}
}

// Music or settings below a folder of the system are open to every plugin.
func TestCheckWalls(t *testing.T) {
	walled(t)
	if err := CheckWalls(t.TempDir(), filepath.Join(t.TempDir(), "not yet")); err != nil {
		t.Error(err)
	}
	for _, kept := range []string{"/etc/kontor", "/usr", "/usr/share/music"} {
		if err := CheckWalls(t.TempDir(), kept); err == nil || !strings.Contains(err.Error(), kept) {
			t.Errorf("%s: %v", kept, err)
		}
	}
}

// A disk that hangs holds up no start: that is no wall, and it says so.
func TestCheckWallsHungDisk(t *testing.T) {
	if CheckWalls() != nil {
		t.Skip("no Landlock here")
	}
	whole, stuck, asked := unlinked, make(chan struct{}), make(chan struct{}, 1)
	unlinked = func(string) (string, error) {
		asked <- struct{}{}
		<-stuck
		runtime.Goexit() // no more reading of unlinked once it is put back
		return "", nil
	}
	defer func() { unlinked = whole }()
	defer close(stuck)

	done := make(chan error, 1)
	go func() { done <- CheckWalls(t.TempDir()) }()
	<-asked
	select {
	case err := <-done:
		if err == nil {
			t.Error("walled in, though nobody knows")
		}
	case <-time.After(3 * keptWait):
		t.Error("the start hangs")
	}
}
