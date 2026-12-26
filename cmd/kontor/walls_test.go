package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"kontor/internal/drivers/plugin"
	"kontor/internal/settings"
	"kontor/internal/testkit"

	"golang.org/x/sys/unix"
)

// The tests run as the program does: sealed, so that the programs it starts
// (ffmpeg, fpcalc, rsync, plugins) are tried that way. A child that is to be
// kontor is left to main.
func TestMain(m *testing.M) {
	plugin.Confine()
	if _, child := os.LookupEnv(mainArgs); !child {
		if err := seal(); err != nil {
			panic(err)
		}
	}
	os.Exit(m.Run())
}

// sealedMain has TestMainSealed ask, after main, whether the process is
// sealed.
const sealedMain = "KONTOR_TEST_SEALED"

// The program itself is sealed: main does it, not only TestMain.
func TestMainSealed(t *testing.T) {
	if _, child := os.LookupEnv(sealedMain); child {
		os.Args = []string{"kontor", "version"}
		main()
		dumpable, err := unix.PrctlRetInt(unix.PR_GET_DUMPABLE, 0, 0, 0, 0)
		fmt.Println("dumpable", dumpable, err)
		os.Exit(0)
	}

	cmd := exec.Command(os.Args[0], "-test.run=^TestMainSealed$")
	cmd.Env = append(os.Environ(), sealedMain+"=1", mainArgs+"=version")
	out, err := cmd.Output()
	if err != nil || !strings.Contains(string(out), "dumpable 0 <nil>") {
		t.Errorf("%q, %v", out, err)
	}
}

// What no plugin may see reaches the service that starts them: a folder of
// the system in kontor.yaml is warned of.
func TestKeptFolders(t *testing.T) {
	if plugin.CheckWalls() != nil {
		t.Skip("this kernel warns whatever lies where")
	}
	config(t, testkit.Folders(t), true)
	for _, c := range []struct {
		trash string
		warn  bool
	}{{"", false}, {"/usr/share/kontor-test-trash", true}} {
		if c.trash != "" {
			path := filepath.Join(os.Getenv(configEnv), settings.FileName)
			text := regexp.MustCompile(`(?m)^trash: .*$`).ReplaceAll(readFile(t, path), []byte("trash: "+c.trash))
			if err := os.WriteFile(path, text, 0o600); err != nil {
				t.Fatal(err)
			}
		}

		view, err := opened(t).fetch.View()
		if err != nil || view.Exposed != c.warn {
			t.Errorf("trash %q: warned %v, %v", c.trash, view.Exposed, err)
		}
	}
}
