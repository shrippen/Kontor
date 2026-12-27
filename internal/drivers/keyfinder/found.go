package keyfinder

import "os/exec"

// Found says whether the program is there; it tells no version.
func Found() bool {
	_, err := exec.LookPath(Program)
	return err == nil
}
