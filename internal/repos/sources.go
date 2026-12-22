package repos

// Sources returns where the albums of the inbox come from, by the name of
// their folder without the lane (W-02).
func (r *Matches) Sources() (map[string]string, error) {
	rows, err := r.db.Query("SELECT name, url FROM sources")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]string{}
	for rows.Next() {
		var name, url string
		if err := rows.Scan(&name, &url); err != nil {
			return nil, err
		}
		out[name] = url
	}
	return out, rows.Err()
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
