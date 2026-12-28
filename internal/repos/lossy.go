package repos

import "kontor/internal/model"

// Codecs sums up the tracks of each album by codec; those that cannot be read
// have none and are left out.
func (r *Albums) Codecs() (map[string][]model.CodecSum, error) {
	return grouped(r.db, `SELECT folder, codec, count(*), sum(bitrate), count(nullif(bitrate, 0)) FROM tracks
		WHERE codec != '' GROUP BY folder, codec ORDER BY folder, codec`, nil, func(row scanner) (string, model.CodecSum, error) {
		var folder string
		var c model.CodecSum
		err := row.Scan(&folder, &c.Codec, &c.Tracks, &c.Bitrates, &c.Rated)
		return folder, c, err
	})
}

// HideLossy keeps an album off the list of the lossy ones.
func (r *Albums) HideLossy(folder string) error {
	_, err := r.db.Exec("INSERT OR IGNORE INTO lossy_hidden (folder) VALUES (?)", folder)
	return err
}

// HiddenLossy are the albums kept off it.
func (r *Albums) HiddenLossy() (map[string]bool, error) {
	return keyed(r.db, "SELECT folder FROM lossy_hidden", nil, member[string])
}

// ShowLossy brings all of them back.
func (r *Albums) ShowLossy() error {
	_, err := r.db.Exec("DELETE FROM lossy_hidden")
	return err
}
