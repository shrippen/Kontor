package repos

// Loudless returns the folders of the albums that lack loudness tags (Z-04).
func (r *Albums) Loudless() ([]string, error) {
	return r.folders("SELECT folder FROM loudless ORDER BY folder")
}
