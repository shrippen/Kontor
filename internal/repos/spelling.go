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
	return eachRow(r.db, "SELECT answer FROM answers WHERE service = ? AND answer <> ''", []any{service}, func(row scanner) error {
		var answer string
		if err := row.Scan(&answer); err != nil {
			return err
		}
		visit(answer)
		return nil
	})
}

// Stamp is another value once an answer of the service that Each visits came,
// was asked anew or went. It reads them, but none has to be decoded.
type Stamp struct {
	Count, Latest int64
	// Sum tells an answer asked anew while Latest lies ahead.
	Sum int64
}

// Stamp returns that of the answers of a service.
func (r *Answers) Stamp(service string) (out Stamp, err error) {
	// The remainders keep the sum of many times in ns from overflowing.
	err = r.db.QueryRow(`SELECT COUNT(*), COALESCE(MAX(asked), 0), COALESCE(SUM(asked % 1000000007), 0)
		FROM answers WHERE service = ? AND answer <> ''`, service).Scan(&out.Count, &out.Latest, &out.Sum)
	return out, err
}
