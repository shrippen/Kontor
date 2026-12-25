package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The container starts as root and hands the config folder to PUID:PGID. A
// link in there must not hand over what it points to, and a config folder that
// is a link must still be handed over with all in it.
func TestEntrypointLinks(t *testing.T) {
	for _, kind := range []string{"folder", "link"} {
		t.Run(kind, func(t *testing.T) {
			dir := t.TempDir()
			config := filepath.Join(dir, "config")
			folder := config
			if kind == "link" {
				folder = filepath.Join(dir, "elsewhere")
			}
			music := filepath.Join(dir, "music")
			for _, path := range []string{folder, music} {
				must(t, os.Mkdir(path, 0o755))
			}
			if kind == "link" {
				must(t, os.Symlink(folder, config))
			}
			must(t, os.WriteFile(filepath.Join(music, "song"), nil, 0o644))
			must(t, os.Symlink(music, filepath.Join(folder, "music")))

			got := chownAsRoot(t, dir, config)
			want := []string{"-h", "4242:4242", config + "/", config + "/music"}
			if !slices.Equal(got, want) {
				t.Errorf("chown got %q, want %q", got, want)
			}
		})
	}
}

// Without a config folder nothing is handed over, least of all "/".
func TestEntrypointNoConfig(t *testing.T) {
	dir := t.TempDir()
	run, record := entrypoint(t, dir, "")
	if out, err := run.CombinedOutput(); err == nil {
		t.Errorf("the script went on: %s", out)
	}
	if _, err := os.Stat(record); err == nil {
		t.Error("chown was called")
	}
}

// chownAsRoot runs entrypoint.sh and returns what it gives chown.
func chownAsRoot(t *testing.T, dir, config string) []string {
	t.Helper()
	run, record := entrypoint(t, dir, config)
	if out, err := run.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}

	args, err := os.ReadFile(record)
	must(t, err)
	return strings.Split(strings.TrimSpace(string(args)), "\n")
}

// entrypoint prepares entrypoint.sh to run as if it were root, and names the
// file that takes the arguments of chown. Stand-ins in PATH for id, chown and
// su-exec: no root needed, and no owner changes. find is the real one.
func entrypoint(t *testing.T, dir, config string) (*exec.Cmd, string) {
	t.Helper()
	bin, record := filepath.Join(dir, "bin"), filepath.Join(dir, "chown.args")
	must(t, os.Mkdir(bin, 0o755))
	for name, script := range map[string]string{
		"id":      "echo 0",
		"chown":   `printf '%s\n' "$@" >>"$RECORD"`,
		"su-exec": "exit 0",
	} {
		must(t, os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+script+"\n"), 0o755))
	}

	run := exec.Command("/bin/sh", "../../entrypoint.sh", "serve")
	run.Env = []string{"PATH=" + bin + ":" + os.Getenv("PATH"), "RECORD=" + record,
		"KONTOR_CONFIG=" + config, "PUID=4242", "PGID=4242"}
	return run, record
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
