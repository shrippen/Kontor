package plugin

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"

	"kontor/internal/model"
)

// What Landlock lets a plugin reach. All else is shut: Kontor's environment,
// database and settings, the music, other plugins.
//
//	read, run   its own folder, /usr /bin /sbin /etc /lib /lib32 /lib64 /libx32
//	read, write <plugin>/data (HOME, TMPDIR), the folder a fetch loads into,
//	            /dev/null /dev/zero /dev/urandom /dev/random
//
// The network stays open.
const (
	// The versions of Landlock ("ABI") that brought a right.
	abiBasic    = 1
	abiRefer    = 2 // rename and link from one folder to another
	abiTruncate = 3
	abiIoctl    = 5
	abiScope    = 6 // signals and abstract sockets
	abiUnix     = 9 // sockets with a path

	// Below this a plugin could empty any file it cannot even open.
	abiEnough = abiTruncate

	seeRights = unix.LANDLOCK_ACCESS_FS_EXECUTE | unix.LANDLOCK_ACCESS_FS_READ_FILE | unix.LANDLOCK_ACCESS_FS_READ_DIR
	// devRights are those of a device such as /dev/null.
	devRights = unix.LANDLOCK_ACCESS_FS_READ_FILE | unix.LANDLOCK_ACCESS_FS_WRITE_FILE | unix.LANDLOCK_ACCESS_FS_TRUNCATE
	// fileRights are all a rule for a single file may name.
	fileRights = devRights | unix.LANDLOCK_ACCESS_FS_EXECUTE | unix.LANDLOCK_ACCESS_FS_IOCTL_DEV | unix.LANDLOCK_ACCESS_FS_RESOLVE_UNIX
	// notOwn is what a plugin has no use for, not even in its own folders.
	notOwn = unix.LANDLOCK_ACCESS_FS_MAKE_CHAR | unix.LANDLOCK_ACCESS_FS_MAKE_BLOCK | unix.LANDLOCK_ACCESS_FS_IOCTL_DEV
)

var devices = []string{"/dev/null", "/dev/zero", "/dev/urandom", "/dev/random"}

// systemDirs are the folders of programs and their files; no rule is made
// for one that is not there. By name: a pattern "/lib*" takes /library too.
func systemDirs() []string {
	return []string{"/usr", "/bin", "/sbin", "/etc", "/lib", "/lib32", "/lib64", "/libx32"}
}

// landlock is the version of Landlock of the kernel, 0 if it has none. A
// filter on system calls (old Docker) may forbid it: that is none, too.
func landlock() (int, error) {
	abi, _, errno := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, 0, 0, unix.LANDLOCK_CREATE_RULESET_VERSION)
	switch errno {
	case 0:
		return int(abi), nil
	case unix.ENOSYS, unix.EOPNOTSUPP, unix.EPERM:
		return 0, nil
	}
	return 0, fmt.Errorf("ask for Landlock: %w", errno)
}

// handled are all rights on files this version knows.
func handled(abi int) uint64 {
	// The first version has the bits up to "make a symlink".
	rights := uint64(unix.LANDLOCK_ACCESS_FS_MAKE_SYM<<1 - 1)
	for _, since := range []struct {
		abi   int
		right uint64
	}{
		{abiRefer, unix.LANDLOCK_ACCESS_FS_REFER},
		{abiTruncate, unix.LANDLOCK_ACCESS_FS_TRUNCATE},
		{abiIoctl, unix.LANDLOCK_ACCESS_FS_IOCTL_DEV},
		{abiUnix, unix.LANDLOCK_ACCESS_FS_RESOLVE_UNIX},
	} {
		if abi >= since.abi {
			rights |= since.right
		}
	}
	return rights
}

// link says whether a rule may follow a path that is a link.
type link int

const (
	follow link = iota
	refuse      // what the plugin may write must be what it is named
)

// ruleset is the set of rules being made.
type ruleset struct {
	fd      int
	handled uint64
}

// open lets rights through at path. What is not there gets no rule, so
// nothing is open there.
func (r ruleset) open(path string, rights uint64, links link) error {
	flags := unix.O_PATH | unix.O_CLOEXEC
	if links == refuse {
		flags |= unix.O_NOFOLLOW
	}
	fd, err := unix.Open(path, flags, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	defer unix.Close(fd)

	var info unix.Stat_t
	if err := unix.Fstat(fd, &info); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	switch info.Mode & unix.S_IFMT {
	case unix.S_IFLNK:
		return fmt.Errorf("%s is a link; make it a folder of its own", path)
	case unix.S_IFDIR:
	default:
		rights &= fileRights
	}

	rule := unix.LandlockPathBeneathAttr{Allowed_access: rights & r.handled, Parent_fd: int32(fd)}
	_, _, errno := unix.Syscall6(unix.SYS_LANDLOCK_ADD_RULE, uintptr(r.fd), unix.LANDLOCK_RULE_PATH_BENEATH, uintptr(unsafe.Pointer(&rule)), 0, 0, 0)
	if errno != 0 {
		return fmt.Errorf("open %s: %w", path, errno)
	}
	return nil
}

// restrict puts the calling thread, and all it starts, behind the walls: see
// for what may be read and run, own for what may be written too. The caller
// keeps its thread locked until the exec.
func restrict(abi int, see, own []string) error {
	attr := unix.LandlockRulesetAttr{Handled_access_fs: handled(abi)}
	if abi >= abiScope {
		attr.Scoped = unix.LANDLOCK_SCOPE_SIGNAL | unix.LANDLOCK_SCOPE_ABSTRACT_UNIX_SOCKET
	}
	fd, _, errno := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, uintptr(unsafe.Pointer(&attr)), unsafe.Sizeof(attr), 0)
	if errno != 0 {
		return fmt.Errorf("make the rules: %w", errno)
	}
	rules := ruleset{fd: int(fd), handled: attr.Handled_access_fs}
	defer unix.Close(rules.fd)

	var errs []error
	for _, path := range see {
		errs = append(errs, rules.open(path, seeRights, follow))
	}
	for _, path := range own {
		errs = append(errs, rules.open(path, rules.handled&^notOwn, refuse))
	}
	for _, path := range devices {
		errs = append(errs, rules.open(path, devRights, follow))
	}
	// Often a link to a file below /run, which names could not be found
	// without.
	errs = append(errs, rules.open("/etc/resolv.conf", unix.LANDLOCK_ACCESS_FS_READ_FILE, follow))
	if err := errors.Join(errs...); err != nil {
		return err
	}

	if _, _, errno := unix.Syscall(unix.SYS_LANDLOCK_RESTRICT_SELF, fd, 0, 0); errno != 0 {
		return fmt.Errorf("close the walls: %w", errno)
	}
	return nil
}

// unlinked is filepath.EvalSymlinks; a test has it hang.
var unlinked = filepath.EvalSymlinks

// real is path without links, as far as it is there.
func real(path string) string {
	if resolved, err := unlinked(path); err == nil {
		return resolved
	}
	return filepath.Clean(path)
}

// within says whether path is dir or lies below it.
func within(path, dir string) bool {
	return path == dir || model.LiesBelow(path, strings.TrimSuffix(dir, "/"))
}

// below is the first of dirs that path lies in, "" if in none.
func below(path string, dirs []string) string {
	at := slices.IndexFunc(dirs, func(dir string) bool { return within(real(path), real(dir)) })
	if at < 0 {
		return ""
	}
	return dirs[at]
}

// CheckWalls says why plugins are not fully shut in here, nil if they are.
// kept are folders no plugin may see: settings, database, music, trash.
func CheckWalls(kept ...string) error {
	abi, err := landlock()
	if err != nil {
		return err
	}
	if abi < abiBasic {
		return errors.New("the kernel has no Landlock")
	}
	if abi < abiEnough {
		return fmt.Errorf("the kernel has Landlock %d, below %d: a plugin can empty files", abi, abiEnough)
	}

	found := make(chan error, 1)
	go func() { found <- apart(kept) }()
	select {
	case err := <-found:
		return err
	case <-time.After(keptWait):
		return errors.New("a disk does not answer, so whether plugins may read it is not known")
	}
}

// keptWait is how long the disks of the folders to keep may take to answer:
// one that hangs must not hold up the start.
const keptWait = 5 * time.Second

// apart refuses folders below those every plugin may read.
func apart(kept []string) error {
	for _, path := range kept {
		if dir := below(path, systemDirs()); dir != "" {
			return fmt.Errorf("%s lies below %s, which every plugin may read", path, dir)
		}
	}
	return nil
}

// reachable says whether the walls let a program run from where it lies.
func reachable(program string, dirs ...string) error {
	if below(program, append(systemDirs(), dirs...)) != "" {
		return nil
	}
	return fmt.Errorf("%s lies outside the plugin folder and the system folders; "+
		"make the venv in the plugin folder with the system's python (python3 -m venv venv)", real(program))
}

// hint explains a refusal of exec: a script names its program in its first
// line.
func hint(err error) string {
	if errors.Is(err, os.ErrPermission) {
		return "; a plugin runs programs of its own folder and of the system only, a venv needs the system's python"
	}
	return ""
}
