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
	rows, err := r.db.Query("SELECT folder, data FROM pairings")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]model.Pairing{}
	for rows.Next() {
		var folder, data string
		if err := rows.Scan(&folder, &data); err != nil {
			return nil, err
		}
		var p model.Pairing
		if err := json.Unmarshal([]byte(data), &p); err != nil {
			return nil, err
		}
		out[folder] = p
	}
	return out, rows.Err()
}

// DropPairing forgets the pairing of a folder.
func (r *Matches) DropPairing(folder string) error {
	_, err := r.db.Exec("DELETE FROM pairings WHERE folder = ?", folder)
	return err
}
