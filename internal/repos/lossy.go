package repos

import "kontor/internal/model"

// Codecs sums up the tracks of each album by codec; those that cannot be read
// have none and are left out.
func (r *Albums) Codecs() (map[string][]model.CodecSum, error) {
	rows, err := r.db.Query(`SELECT folder, codec, count(*), sum(bitrate), count(nullif(bitrate, 0)) FROM tracks
		WHERE codec != '' GROUP BY folder, codec ORDER BY folder, codec`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string][]model.CodecSum{}
	for rows.Next() {
		var folder string
		var c model.CodecSum
		if err := rows.Scan(&folder, &c.Codec, &c.Tracks, &c.Bitrates, &c.Rated); err != nil {
			return nil, err
		}
		out[folder] = append(out[folder], c)
	}
	return out, rows.Err()
}

// HideLossy keeps an album off the list of the lossy ones.
func (r *Albums) HideLossy(folder string) error {
	_, err := r.db.Exec("INSERT OR IGNORE INTO lossy_hidden (folder) VALUES (?)", folder)
	return err
}

// HiddenLossy are the albums kept off it.
func (r *Albums) HiddenLossy() (map[string]bool, error) {
	rows, err := r.db.Query("SELECT folder FROM lossy_hidden")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]bool{}
	for rows.Next() {
		var folder string
		if err := rows.Scan(&folder); err != nil {
			return nil, err
		}
		out[folder] = true
	}
	return out, rows.Err()
}

// ShowLossy brings all of them back.
func (r *Albums) ShowLossy() error {
	_, err := r.db.Exec("DELETE FROM lossy_hidden")
	return err
}
