package testkit

// ForgetLeft lets Tree wait for a probe again, after a test left one behind.
func ForgetLeft() { leftBehind.Store(false) }
