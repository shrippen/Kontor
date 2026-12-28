package repos

// Sources returns where the albums of the inbox come from, by the name of
// their folder without the lane (W-02).
func (r *Matches) Sources() (map[string]string, error) {
	return keyed(r.db, "SELECT name, url FROM sources", nil, pair[string, string])
}

// SetSource stores, or replaces, where an album comes from; "" forgets it.
func (r *Matches) SetSource(name, url string) error {
	if url == "" {
		_, err := r.db.Exec("DELETE FROM sources WHERE name = ?", name)
		return err
	}
	_, err := r.db.Exec("INSERT OR REPLACE INTO sources (name, url) VALUES (?, ?)", name, url)
	return err
}
