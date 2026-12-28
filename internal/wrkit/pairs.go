package wrkit

// LikePairs counts the pairs of letters both texts have, for other spellings,
// 1 at most: "Open Sea" and "Opensea", "Colour" and "Color".
func LikePairs(a, b string) float64 {
	if a == b {
		return 1
	}
	left, right := pairs(a), pairs(b)
	count := map[[2]rune]int{}
	for _, pair := range left {
		count[pair]++
	}
	common := 0
	for _, pair := range right {
		if count[pair] > 0 {
			count[pair]--
			common++
		}
	}
	return 2 * float64(common) / float64(max(len(left)+len(right), 1))
}

func pairs(text string) (out [][2]rune) {
	runes := []rune(text)
	for i := 1; i < len(runes); i++ {
		out = append(out, [2]rune{runes[i-1], runes[i]})
	}
	return out
}
