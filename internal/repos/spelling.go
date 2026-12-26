package repos

import (
	"encoding/json"
	"slices"

	"kontor/internal/model"
)

// Apart returns the groups of spellings the owner keeps apart.
func (r *Albums) Apart(kind model.NameKind) ([][]string, error) {
	lists, err := r.folders("SELECT names FROM spelling_apart WHERE kind = ?", kind)
	if err != nil {
		return nil, err
	}
	out := make([][]string, len(lists))
	for i, text := range lists {
		if err := json.Unmarshal([]byte(text), &out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// SetApart keeps a group of spellings apart.
func (r *Albums) SetApart(kind model.NameKind, names []string) error {
	text, err := json.Marshal(slices.Sorted(slices.Values(names)))
	if err != nil {
		return err
	}
	_, err = r.db.Exec("INSERT OR IGNORE INTO spelling_apart (kind, names) VALUES (?, ?)", kind, string(text))
	return err
}

// Rejoin no longer keeps a group of spellings apart.
func (r *Albums) Rejoin(kind model.NameKind, names []string) error {
	text, err := json.Marshal(slices.Sorted(slices.Values(names)))
	if err != nil {
		return err
	}
	_, err = r.db.Exec("DELETE FROM spelling_apart WHERE kind = ? AND names = ?", kind, string(text))
	return err
}

// Each calls visit with every answer a service gave that had something.
func (r *Answers) Each(service string, visit func(answer string)) error {
	rows, err := r.db.Query("SELECT answer FROM answers WHERE service = ? AND answer <> ''", service)
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		var answer string
		if err := rows.Scan(&answer); err != nil {
			return err
		}
		visit(answer)
	}
	return rows.Err()
}
