//go:build race

package bookcare

// seeds are the cases of a large random test: with the race detector the first few, and
// those that show what is rare.
func seeds(_, few uint64, rare ...uint64) []uint64 {
	return append(upTo(few), rare...)
}
