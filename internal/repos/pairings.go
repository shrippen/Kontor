package repos

import (
	"encoding/json"

	"kontor/internal/model"
)

// SetPairing stores, or replaces, the pairing of its folder.
func (r *Matches) SetPairing(p model.Pairing) error {
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	_, err = r.db.Exec("INSERT OR REPLACE INTO pairings (folder, data) VALUES (?, ?)", p.Folder, string(data))
	return err
}

// Pairings returns every stored pairing, by folder.
func (r *Matches) Pairings() (map[string]model.Pairing, error) {
	return keyed(r.db, "SELECT folder, data FROM pairings", nil, func(row scanner) (string, model.Pairing, error) {
		var folder, data string
		var p model.Pairing
		if err := row.Scan(&folder, &data); err != nil {
			return folder, p, err
		}
		if err := json.Unmarshal([]byte(data), &p); err != nil {
			return folder, p, err
		}
		return folder, p, nil
	})
}

// DropPairing forgets the pairing of a folder.
func (r *Matches) DropPairing(folder string) error {
	_, err := r.db.Exec("DELETE FROM pairings WHERE folder = ?", folder)
	return err
}
