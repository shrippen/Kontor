package files

import "time"

// SetToneWait changes how long OpenTone waits and returns what it was.
func SetToneWait(wait time.Duration) time.Duration {
	was := toneWait
	toneWait = wait
	return was
}
