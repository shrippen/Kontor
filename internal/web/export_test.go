package web

// QuickLinks are the addresses of all pages and actions the search names
// without a library of audiobooks.
func QuickLinks() (out []string) {
	for _, l := range append(append([]quickLink{}, quickPages...), quickActions...) {
		out = append(out, l.link)
	}
	return out
}
