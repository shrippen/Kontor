package testkit

import (
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"syscall"
	"testing"
)

// childEnv is set for a test that AsUser runs once more.
const childEnv = "KONTOR_TEST_CHILD"

// The rights of root to open what a folder's mode forbids, and how to give them up
// (linux/capability.h, linux/prctl.h).
const (
	capOverride = 1
	capSearch   = 2
	capDrop     = 24
)

// AsUser runs a test of folders nobody may look into. Root may look into all, so
// for root the test runs once more in a program that has lost that right.
func AsUser(t *testing.T, test func(t *testing.T)) {
	t.Helper()
	if canShut(t) {
		test(t)
		return
	}
	if os.Getenv(childEnv) != "" {
		t.Skip("this user opens everything")
	}

	// Of the thread alone, which ends with this goroutine as it is not unlocked.
	done := make(chan struct{})
	var out []byte
	var err error
	go func() {
		defer close(done)
		runtime.LockOSThread()
		for _, right := range []uintptr{capOverride, capSearch} {
			if _, _, no := syscall.RawSyscall(syscall.SYS_PRCTL, capDrop, right, 0); no != 0 {
				err = no
				return
			}
		}
		child := exec.Command(os.Args[0], "-test.v", "-test.run", "^"+strings.ReplaceAll(regexp.QuoteMeta(t.Name()), "/", "$/^")+"$")
		child.Env = append(os.Environ(), childEnv+"=1")
		out, err = child.CombinedOutput()
	}()
	<-done
	switch {
	case out == nil:
		t.Skip("root cannot give up its rights here:", err)
	case strings.Contains(string(out), "--- SKIP"):
		t.Skipf("%s", out)
	case err != nil || !strings.Contains(string(out), "--- PASS"):
		t.Errorf("%v\n%s", err, out)
	}
}

// canShut says whether a folder can be shut for this user.
func canShut(t *testing.T) bool {
	t.Helper()
	dir := t.TempDir()
	check(t, os.Chmod(dir, 0))
	_, err := os.ReadDir(dir)
	check(t, os.Chmod(dir, 0o755))
	return err != nil
}

// Close takes from a folder the right to look into it, until the test ends.
func Close(t *testing.T, dir string) {
	t.Helper()
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	check(t, os.Chmod(dir, 0))
}
