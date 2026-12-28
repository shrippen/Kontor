package repos

import "kontor/internal/model"

// Titles returns every album with its folder and names alone: what a search
// by name needs, without what lists show besides.
func (r *Albums) Titles() ([]model.Card, error) {
	return collect(r.db, "SELECT folder, artist, title, year FROM albums", nil, func(row scanner) (model.Card, error) {
		var c model.Card
		err := row.Scan(&c.Folder, &c.Artist, &c.Title, &c.Year)
		return c, err
	})
}
