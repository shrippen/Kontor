package health

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"syscall"
)

// unknownError stands for an error that is none of the known ones.
const unknownError = "unknown"

// systemErrors are those of the system a change or job may fail with.
var systemErrors = []error{
	syscall.ENOSPC, syscall.EDQUOT, syscall.EACCES, syscall.EPERM, syscall.EROFS, syscall.ENOENT, syscall.EEXIST,
	syscall.EIO, syscall.EXDEV, syscall.ESTALE, syscall.ENOTDIR, syscall.EBUSY, syscall.ENAMETOOLONG,
	syscall.EILSEQ, syscall.EINVAL, syscall.EMFILE, syscall.ENOMEM, syscall.ENOTCONN, syscall.ETIMEDOUT,
	fs.ErrNotExist, fs.ErrPermission, context.DeadlineExceeded,
}

// namedIn are the known errors whose words a free text holds. Only their own
// words go on, nothing of the text.
//
//	"rename /a/x: no space left on device" -> "no space left on device"
func namedIn(text string, known []error) string {
	var out []string
	for _, one := range slices.Concat(known, systemErrors) {
		if words := one.Error(); strings.Contains(text, words) && !slices.Contains(out, words) {
			out = append(out, words)
		}
	}
	if len(out) == 0 {
		return unknownError
	}
	return strings.Join(out, "; ")
}

// kindOf tells an error by the types at its root and the known errors it is.
//
//	&fs.PathError{Err: syscall.ENOSPC} -> "syscall.Errno: no space left on device"
func kindOf(err error, known []error) string {
	var names []string
	for _, one := range slices.Concat(known, systemErrors) {
		if words := one.Error(); errors.Is(err, one) && !slices.Contains(names, words) {
			names = append(names, words)
		}
	}
	if len(names) == 0 {
		names = []string{unknownError}
	}
	return strings.Join(roots(err), ", ") + ": " + strings.Join(names, "; ")
}

// roots are the types of the errors that wrap no other.
func roots(err error) []string {
	var inner []error
	switch wraps := err.(type) {
	case interface{ Unwrap() error }:
		inner = []error{wraps.Unwrap()}
	case interface{ Unwrap() []error }:
		inner = wraps.Unwrap()
	}
	var out []string
	for _, one := range inner {
		if one == nil {
			continue
		}
		for _, name := range roots(one) {
			if !slices.Contains(out, name) {
				out = append(out, name)
			}
		}
	}
	if len(out) == 0 {
		return []string{fmt.Sprintf("%T", err)}
	}
	return out
}
