package repos

import "kontor/internal/model"

// Titles returns every album with its folder and names alone: what a search
// by name needs, without what lists show besides.
func (r *Albums) Titles() ([]model.Card, error) {
	rows, err := r.db.Query("SELECT folder, artist, title, year FROM albums")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.Card
	for rows.Next() {
		var c model.Card
		if err := rows.Scan(&c.Folder, &c.Artist, &c.Title, &c.Year); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
