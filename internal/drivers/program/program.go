// Package program runs the local programs Kontor works with (ffmpeg, fpcalc,
// keyfinder-cli, rsync) and says how a run ended. They read files of unknown
// origin, so they get nothing of Kontor's environment that is secret.
package program

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"syscall"
	"time"
)

const (
	// StopWait is how long a killed program, or a child of it, may hold its
	// output open.
	StopWait = time.Second
	// versionWait is how long a program may take to tell its version.
	versionWait = 5 * time.Second
)

// passed are the variables a program gets. The others may be keys of
// services, passwords or KONTOR_SECRET_KEY.
var passed = []string{"PATH", "HOME", "TMPDIR", "LANG"}

// Command is exec.CommandContext for a program that needs no secret.
func Command(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.WaitDelay = StopWait
	cmd.Env = []string{} // nil would pass on everything
	for _, key := range passed {
		if value, set := os.LookupEnv(key); set {
			cmd.Env = append(cmd.Env, key+"="+value)
		}
	}
	return cmd
}

// End is how a run ended.
type End int

const (
	Done     End = iota
	Canceled     // by the ctx
	Stopped      // killed from outside, e.g. because memory ran out: says nothing about the file
	Failed       // by itself, or by a crash: may come from the file
	Missing      // it never ran
)

// Ended tells it from the error of the run.
func Ended(ctx context.Context, err error) End {
	exit := new(exec.ExitError)
	switch {
	case err == nil:
		return Done
	case ctx.Err() != nil:
		return Canceled
	case !errors.As(err, &exit):
		return Missing
	}
	status, ok := exit.Sys().(syscall.WaitStatus)
	if ok && (status.Signal() == syscall.SIGKILL || status.Signal() == syscall.SIGTERM) {
		return Stopped
	}
	return Failed
}

// Version is what a program says of itself when called with flag.
// exec.ErrNotFound: it is missing.
func Version(ctx context.Context, name, flag string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, versionWait)
	defer cancel()
	out, err := Command(ctx, name, flag).Output()
	return string(out), err
}
