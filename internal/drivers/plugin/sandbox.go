package plugin

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"syscall"

	"golang.org/x/sys/unix"
)

// A plugin is started through Kontor itself, which shuts itself in and then
// becomes the plugin. Process, group, pipes and signals stay the same:
//
//	Kontor ─► Kontor <sandboxArg> ── walls (walls.go) ── exec ─► plugin
const (
	sandboxArg = "sandbox-of-a-plugin"
	// sandboxFailed is the exit status if the plugin was not started, as of
	// a shell that cannot run a program.
	sandboxFailed = 126
)

// confined tells that Confine ran: without it a start of this program would
// run it a second time instead of a sandbox.
var confined bool

var errNoHook = errors.New("this program cannot shut a plugin in")

// order is what follows sandboxArg.
type order struct {
	dir, data string
	load      string // "" but for a fetch
	command   []string
}

func (o order) args() []string {
	return append([]string{sandboxArg, o.dir, o.data, o.load}, o.command...)
}

func readOrder(args []string) (order, error) {
	const folders = 3
	if len(args) <= folders {
		return order{}, errors.New("too few arguments")
	}
	return order{dir: args[0], data: args[1], load: args[2], command: args[folders:]}, nil
}

// Confine must be the first thing main does, and TestMain of every test that
// runs plugins. Started as a sandbox it becomes the plugin and never returns.
func Confine() {
	if len(os.Args) < 2 || os.Args[1] != sandboxArg {
		confined = true
		return
	}
	err := become(os.Args[2:])
	fmt.Fprintln(os.Stderr, "kontor: sandbox:", err)
	os.Exit(sandboxFailed)
}

// become shuts this process in and replaces it with the plugin; it returns
// only if that fails. A kernel without Landlock starts the plugin open, see
// CheckWalls.
func become(args []string) error {
	o, err := readOrder(args)
	if err != nil {
		return err
	}
	// Landlock holds for one thread; the exec must come from it.
	runtime.LockOSThread()
	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		return fmt.Errorf("no new privileges: %w", err)
	}
	abi, err := landlock()
	if err != nil {
		return err
	}

	program := o.command[0]
	if abi >= abiBasic {
		if err := reachable(program, o.dir, o.data); err != nil {
			return err
		}
		if err := restrict(abi, append(systemDirs(), o.dir), []string{o.data, o.load}); err != nil {
			return err
		}
	}
	err = syscall.Exec(program, o.command, os.Environ())
	return fmt.Errorf("run %s: %w%s", program, err, hint(err))
}
