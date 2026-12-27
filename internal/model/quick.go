package model

// StartsFirst returns at most count of what a search found: those that begin
// with what was typed before those that only hold it, each in the order given.
//
//	"fog": "Sea Fog", "Fog" -> "Fog", "Sea Fog"
func StartsFirst[T any](found []T, count int, begins func(T) bool) []T {
	var first, later []T
	for _, one := range found {
		if begins(one) {
			first = append(first, one)
			continue
		}
		later = append(later, one)
	}
	out := append(first, later...)
	return out[:min(count, len(out))]
}
