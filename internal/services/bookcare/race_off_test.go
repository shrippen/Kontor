//go:build !race

package bookcare

// seeds are the cases of a large random test: here all of them.
func seeds(all, _ uint64, _ ...uint64) []uint64 { return upTo(all) }
